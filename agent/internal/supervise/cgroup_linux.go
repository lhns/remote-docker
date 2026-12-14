//go:build linux

package supervise

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	cgroupRoot = "/sys/fs/cgroup"

	// cgroupTries bounds the move loop. A process added mid-move (kubectl exec,
	// an exec probe) makes the controller write fail with EBUSY; dind's own
	// wrapper loops on it the same way.
	cgroupTries = 50
)

var cgroupRetryDelay = 100 * time.Millisecond

// nestCgroup moves the agent into an "agent" child of its own cgroup, enables
// the controllers for the siblings and returns the --cgroup-parent argument for
// dockerd, or "" when nothing was done. Any failure is a warning and "": the
// daemon then starts as it always did.
//
// Without it, in a host cgroup namespace dockerd's default parent /docker is
// the node's root and every container runs outside the pod (ADR 0035,
// 2026-12-14).
func nestCgroup(args []string, log *slog.Logger) string {
	raw, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		log.Warn("cgroup nesting: reading /proc/self/cgroup", "err", err)
		return ""
	}
	_, statErr := os.Stat(filepath.Join(cgroupRoot, "cgroup.controllers"))
	own, parent, skip := cgroupPlan(string(raw), statErr == nil, args)
	if skip != "" {
		log.Info("cgroup nesting skipped: " + skip)
		return ""
	}
	if err := moveIntoChild(cgroupRoot, own); err != nil {
		log.Warn("cgroup nesting failed; starting dockerd without --cgroup-parent", "cgroup", own, "err", err)
		return ""
	}
	log.Info("dockerd will run under the agent's cgroup", "cgroup-parent", parent)
	return "--cgroup-parent=" + parent
}

// moveIntoChild moves every process of root+own into root+own/agent and then
// enables the controllers on own, which the kernel allows only once own holds
// no process itself.
func moveIntoChild(root, own string) error {
	dir := filepath.Join(root, own)
	child := filepath.Join(dir, agentCgroup)
	if err := os.MkdirAll(child, 0o755); err != nil {
		return fmt.Errorf("creating %s: %w", child, err)
	}
	var err error
	for range cgroupTries {
		if err = moveProcs(dir, child); err == nil {
			err = enableControllers(dir)
		}
		if !errors.Is(err, syscall.EBUSY) {
			return err
		}
		time.Sleep(cgroupRetryDelay)
	}
	return err
}

func moveProcs(dir, child string) error {
	raw, err := os.ReadFile(filepath.Join(dir, "cgroup.procs"))
	if err != nil {
		return fmt.Errorf("listing processes: %w", err)
	}
	for _, pid := range strings.Fields(string(raw)) {
		if _, err := strconv.Atoi(pid); err != nil {
			continue
		}
		// A process that exited meanwhile fails the write; nothing to move.
		_ = appendFile(filepath.Join(child, "cgroup.procs"), pid)
	}
	return nil
}

func enableControllers(dir string) error {
	raw, err := os.ReadFile(filepath.Join(dir, "cgroup.controllers"))
	if err != nil {
		return fmt.Errorf("listing controllers: %w", err)
	}
	var enable []string
	for _, c := range strings.Fields(string(raw)) {
		enable = append(enable, "+"+c)
	}
	if len(enable) == 0 {
		return nil
	}
	if err := appendFile(filepath.Join(dir, "cgroup.subtree_control"), strings.Join(enable, " ")); err != nil {
		return fmt.Errorf("enabling controllers: %w", err)
	}
	return nil
}

// appendFile is one write of s, which cgroupfs takes as one command.
func appendFile(name, s string) error {
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(s + "\n"); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
