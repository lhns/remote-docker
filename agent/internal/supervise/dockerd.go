// Package supervise keeps dockerd running inside the workspace.
package supervise

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"

	"github.com/lhns/remote-docker/core/logx"
)

// Dockerd runs the workspace's Docker daemon and restarts it if it dies.
//
// Supervised rather than started and forgotten: a daemon that crashes leaves
// the container running and looking healthy, still accepting SSH, while every
// Docker call fails.
type Dockerd struct {
	// Args are passed through, typically from WORKSPACE_DOCKERD_ARGS.
	Args []string

	// Socket is where the daemon is expected to appear.
	Socket string

	// ExecRoot is dockerd's --exec-root, given a tmpfs of its own before the
	// daemon is first started. Empty means leave it alone, which is what every
	// test here wants and what a caller who has not thought about it gets. See
	// prepareExecRoot.
	ExecRoot string

	// NestCgroup nests the agent under its own cgroup and gives dockerd a
	// --cgroup-parent below it, where the agent sees the host cgroup tree. See
	// nestCgroup.
	NestCgroup bool

	// StartTimeout bounds how long to wait for the socket before reporting
	// that the daemon did not come up.
	StartTimeout time.Duration

	// Log receives progress. defaults() fills it with logx.Discard(), so it is
	// never nil by the time anything logs; nil is not silence, that is.
	Log *slog.Logger

	// cgroupParent is the --cgroup-parent argument nestCgroup chose, if any.
	cgroupParent string

	mu      sync.Mutex
	current *exec.Cmd
}

const (
	// command is the entrypoint to run: dind's own script, which sets up
	// iptables, deletes a stale docker*.pid and runs dockerd under tini.
	command = "dockerd-entrypoint.sh"

	// restartDelay is how long to wait before restarting a daemon that died.
	restartDelay = 2 * time.Second

	// stopTimeout is how long a daemon asked to stop has before it is killed:
	// dockerd's own --shutdown-timeout, 15s by default, and a little over.
	// (Read 2026-09-23 as DefaultShutdownTimeout in moby daemon/config/config.go;
	// re-check with `dockerd --help | grep shutdown-timeout`.)
	stopTimeout = 20 * time.Second

	DefaultSocket       = "/var/run/docker.sock"
	DefaultStartTimeout = 90 * time.Second
)

// Run starts the daemon and keeps it running until ctx is done.
//
// It returns only when ctx is cancelled: a daemon that keeps dying is a
// condition to report and retry, not one to give up on, because the container
// would then be restarted by the orchestrator anyway and lose every session
// with it.
func (d *Dockerd) Run(ctx context.Context) error {
	d.applyDefaults()

	// Once, before the first daemon and not between restarts: a tmpfs mounted
	// under a daemon that is already serving from the exec-root would take its
	// runtime state away mid-flight.
	prepareExecRoot(d.ExecRoot, d.Socket, d.Log)

	// ADR 0035 (2026-12-14): containers must land under the pod, not the node.
	if d.NestCgroup {
		d.cgroupParent = nestCgroup(d.Args, d.Log)
	}

	for ctx.Err() == nil {
		if err := d.runOnce(ctx); err != nil && ctx.Err() == nil {
			d.Log.Warn("dockerd exited; restarting", "err", err, "in", restartDelay)
		}

		select {
		case <-ctx.Done():
			return nil
		case <-time.After(restartDelay):
		}
	}
	return nil
}

// args is the command line handed to dockerd-entrypoint.sh.
//
// `dockerd` is named FIRST, and that word is what keeps this daemon off TCP:
// the reason is on the command daemons.Plan builds, and here it is the
// namespace every shell of this workspace runs in that would hold an
// unauthenticated Docker API.
//
// The socket is then ours to state, and it is the one WaitReady watches for.
// The script would have derived it from DOCKER_HOST, which is a second place
// for the two to disagree.
func (d *Dockerd) args() []string {
	d.applyDefaults()
	argv := []string{"dockerd", "--host=unix://" + d.Socket}
	if d.cgroupParent != "" {
		argv = append(argv, d.cgroupParent)
	}
	return append(argv, d.Args...)
}

func (d *Dockerd) runOnce(ctx context.Context) error {
	cmd := exec.CommandContext(ctx, command, d.args()...)
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	// Cancelling is the agent shutting down, and the default here is SIGKILL:
	// a killed daemon leaves its runtime state for the next start (see
	// daemons.ExecRoot). tini forwards the SIGTERM.
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = stopTimeout

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("starting %s: %w", command, err)
	}

	d.mu.Lock()
	d.current = cmd
	d.mu.Unlock()

	d.Log.Info("started " + command)
	return cmd.Wait()
}

// WaitReady blocks until the daemon's socket appears, or the timeout passes.
//
// Callers should not treat a timeout as fatal. The workspace is still worth
// serving without a daemon: a user can log in and see what went wrong, which
// is more useful than a container that exits and takes the evidence with it.
func (d *Dockerd) WaitReady(ctx context.Context) error {
	d.applyDefaults()

	deadline := time.Now().Add(d.StartTimeout)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(d.Socket); err == nil {
			d.Log.Info("dockerd is ready")
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
	return fmt.Errorf("supervise: %s did not appear within %s", d.Socket, d.StartTimeout)
}

// Stop asks the daemon to shut down.
func (d *Dockerd) Stop() error {
	d.mu.Lock()
	cmd := d.current
	d.mu.Unlock()

	if cmd == nil || cmd.Process == nil {
		return nil
	}
	// SIGTERM, not Kill: dockerd stops its containers and flushes its state,
	// and killing it risks leaving the graph driver inconsistent.
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return err
	}
	return nil
}

func (d *Dockerd) applyDefaults() {
	if d.Socket == "" {
		d.Socket = DefaultSocket
	}
	if d.StartTimeout == 0 {
		d.StartTimeout = DefaultStartTimeout
	}
	if d.Log == nil {
		d.Log = logx.Discard()
	}
}
