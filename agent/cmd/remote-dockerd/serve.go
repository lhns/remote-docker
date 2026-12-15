package main

import (
	"cmp"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/crypto/ssh"

	"github.com/lhns/remote-docker/agent/internal/daemons"
	"github.com/lhns/remote-docker/agent/internal/dockercli"
	"github.com/lhns/remote-docker/agent/internal/elevate"
	"github.com/lhns/remote-docker/agent/internal/ephemeral"
	"github.com/lhns/remote-docker/agent/internal/sshd"
	"github.com/lhns/remote-docker/agent/internal/supervise"
	"github.com/lhns/remote-docker/agent/internal/unions"
	"github.com/lhns/remote-docker/core-agent/accounts"
	"github.com/lhns/remote-docker/core-agent/tokens"
	"github.com/lhns/remote-docker/core-agent/wslisten"
	"github.com/lhns/remote-docker/core/logx"
	"github.com/lhns/remote-docker/core/workspace"
)

// Environment variables the workspace image sets, kept compatible with the
// shell implementation so an existing deployment needs no change.
const (
	envStateDir   = "WORKSPACE_STATE_DIR"
	envKeysDir    = "WORKSPACE_KEYS_DIR"
	envHostKeys   = "WORKSPACE_HOSTKEY_DIR"
	envUIDBase    = "WORKSPACE_UID_BASE"
	envPortBase   = "WORKSPACE_PORT_BASE"
	envShell      = "WORKSPACE_SHELL"
	envDockerd    = "WORKSPACE_DOCKERD_ARGS"
	envEnableDind = "WORKSPACE_ENABLE_DIND"
	envPollSecs   = "WORKSPACE_KEY_POLL_INTERVAL"
)

// envDockerdCgroupNest, false, starts dockerd with its default cgroup parent
// instead of one under the agent's own cgroup (ADR 0035).
const envDockerdCgroupNest = "WORKSPACE_DOCKERD_CGROUP_NEST"

// envEnrolledKeys is the one keys directory the agent writes; WORKSPACE_KEYS_DIR
// is the operator's, a comma-separated list the agent only reads (ADR 0052).
const envEnrolledKeys = "WORKSPACE_ENROLLED_KEYS_DIR"

// preferredPortTimeout bounds asking a machine's volumes which port they
// were built for. Generous, because it may include a cold daemon's boot, and
// paid only by a machine this workspace has no record of.
const preferredPortTimeout = 90 * time.Second

const (
	// envAccountPrefix goes in front of the unix user name, so an enrolled
	// `alice` does not take the name `alice` in the machine's own passwd file
	// (ADR 0025). The account name, the login name and the port are unchanged.
	envAccountPrefix = "WORKSPACE_ACCOUNT_PREFIX"

	// envPerUserDind gives each account its own dockerd (ADR 0019) instead of
	// sharing one (ADR 0012).
	//
	// Defaults to ON. Set it false for the shared daemon, which stays
	// supported rather than deprecated: a single-account workspace has nothing
	// to separate and would pay for separation in memory and in a duplicated
	// layer cache.
	//
	// Turning it on is a BREAKING upgrade for a workspace that has users --
	// images and volumes built under the shared daemon are invisible from an
	// account's own. The old data is still in the shared /var/lib/docker.
	envPerUserDind = "WORKSPACE_PER_USER_DIND"

	// envDindImage and envDindStorage tune the per-account daemons. The
	// storage driver is not inherited from the parent, so a deployment whose
	// graph volume is Ceph-backed has to say fuse-overlayfs here too.
	envDindImage   = "WORKSPACE_DIND_IMAGE"
	envDindStorage = "WORKSPACE_DIND_STORAGE_DRIVER"

	// envDindReady bounds how long a cold per-account daemon has to answer, in
	// seconds; see daemons.DefaultReadyTimeout. A shell waits on it, since
	// sshd calls Ensure before opening one, so it is also how long an account
	// whose daemon will not start waits for a prompt.
	envDindReady = "WORKSPACE_DAEMON_READY_TIMEOUT"

	// envDindMounts adds bind mounts to every account's daemon; the format and
	// what it is for are on daemons.ParseMounts.
	envDindMounts = "WORKSPACE_DIND_MOUNTS"

	// envEphemeral names, comma-separated, the accounts whose clients are
	// ephemeral: each client run is its own client (ADR 0050).
	envEphemeral = "WORKSPACE_EPHEMERAL_ACCOUNTS"

	// envEphemeralMax caps an account's runs, live or in grace, and
	// envEphemeralGrace is how long a run outlives its last connection.
	envEphemeralMax   = "WORKSPACE_EPHEMERAL_MAX_CLIENTS"
	envEphemeralGrace = "WORKSPACE_EPHEMERAL_GRACE"

	// envAdmins names, comma-separated, the accounts that manage every
	// account under `remote` (ADR 0053). Only the operator edits it.
	envAdmins = "WORKSPACE_ADMINS"

	// envUserTokens, false, lets only admins create tokens through `remote`.
	// The operator's `remote-dockerd token create` is unaffected.
	envUserTokens = "WORKSPACE_USER_TOKENS"

	// envEphemeralContainers also removes an expired run's containers and
	// its compose networks.
	envEphemeralContainers = "WORKSPACE_EPHEMERAL_CLEANUP_CONTAINERS"
)

func newServeCommand() *cobra.Command {
	var addr, wsAddr string

	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Run the workspace agent",
		Long: `Runs as PID 1 in the workspace container: starts and supervises dockerd,
provisions an account per enrolled public key, and serves SSH.

Replaces sshd, the key watcher, the mount helpers and sudo.`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return serve(addr, wsAddr)
		},
	}
	cmd.Flags().StringVar(&addr, "addr", ":2222", "address to serve SSH on")

	// On by default, and empty turns it off. Off by default would mean every
	// existing workspace needs a redeploy before a client can reach it through
	// a proxy, which is most of the difficulty this exists to remove -- and it
	// is not a weaker door, because the same SSH handshake runs inside it.
	cmd.Flags().StringVar(&wsAddr, "ws-addr", ":2280",
		"address to serve SSH over a WebSocket on; empty disables it")
	return cmd
}

func serve(addr, wsAddr string) error {
	log := logger("workspace")

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	perUserDind := envOr(envPerUserDind, "true") == "true"

	stateDir := envOr(envStateDir, defaultStateDir)
	keysDirs := commaList(os.Getenv(envKeysDir), []string{filepath.Join(stateDir, "authorized_keys.d")})
	enrolledDir := enrolledDirFor(stateDir)
	hostKeyDir := hostKeyDirFor(stateDir)

	for _, dir := range append([]string{stateDir, hostKeyDir}, keysDirs...) {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("creating %s: %w", dir, err)
		}
	}
	if err := accounts.CheckDirs(keysDirs, enrolledDir); err != nil {
		return fmt.Errorf("%s, %s: %w", envKeysDir, envEnrolledKeys, err)
	}
	// Not fatal: the operator's keys still work without it, and only enrolling
	// a key needs it (ADR 0052).
	if err := os.MkdirAll(enrolledDir, 0o755); err != nil {
		log.Warn("cannot create the enrolled keys directory; this workspace cannot store keys",
			"dir", enrolledDir, "err", err)
	}

	mapping := workspace.Mapping{
		UIDBase:  envInt(envUIDBase, workspace.DefaultUIDBase),
		PortBase: envInt(envPortBase, workspace.DefaultPortBase),
	}
	if err := mapping.Validate(); err != nil {
		return err
	}

	ephemeralSet, err := accountSet(envEphemeral, os.Getenv(envEphemeral))
	if err != nil {
		return err
	}
	admins, err := accountSet(envAdmins, os.Getenv(envAdmins))
	if err != nil {
		return err
	}
	if len(admins) > 0 {
		log.Info("these accounts are admins", "var", envAdmins,
			"accounts", strings.Join(slices.Sorted(maps.Keys(admins)), ","))
	}
	userTokens, err := envBool(envUserTokens, os.Getenv(envUserTokens), true)
	if err != nil {
		return err
	}
	if !userTokens {
		log.Info("only admins create tokens", "var", envUserTokens)
	}
	maxRuns, grace, err := ephemeralLimits(os.Getenv(envEphemeralMax), os.Getenv(envEphemeralGrace))
	if err != nil {
		return err
	}
	cleanContainers, err := envBool(envEphemeralContainers, os.Getenv(envEphemeralContainers), false)
	if err != nil {
		return err
	}
	if len(ephemeralSet) > 0 {
		log.Info("these accounts' clients are ephemeral", "var", envEphemeral,
			"accounts", strings.Join(slices.Sorted(maps.Keys(ephemeralSet)), ","),
			"max-clients", maxRuns, "grace", grace, "cleanup-containers", cleanContainers)
	}

	pruneCfg, err := pruneSettings(os.Getenv(envPruneAfter), os.Getenv(envPruneAbove),
		os.Getenv(envPruneContainers), os.Getenv(envPruneVolumes), os.Getenv(envPruneInterval), os.Getenv(envPruneFloor))
	if err != nil {
		return err
	}

	// Bound now so a bad address stops the start; served once everything it
	// reads exists.
	metricsLn, err := listenMetrics(os.Getenv(envMetricsAddr))
	if err != nil {
		return err
	}
	if metricsLn != nil {
		defer metricsLn.Close()
	}
	agentMetrics := newAgentMetrics()

	var wg sync.WaitGroup

	// dockerd first: an account can be provisioned without it, but the
	// workspace is not much use until the daemon is up, and starting it early
	// overlaps its boot with everything else.
	dockerdArgs := strings.Fields(os.Getenv(envDockerd))
	nestCgroup, err := envBool(envDockerdCgroupNest, os.Getenv(envDockerdCgroupNest), true)
	if err != nil {
		return err
	}
	daemon := &supervise.Dockerd{
		Args: dockerdArgs,
		Log:  logger("dockerd"),
		// Set here rather than defaulted inside supervise, so the mount happens
		// only where the agent is about to start a daemon itself: with
		// WORKSPACE_ENABLE_DIND=false the operator starts dockerd, Run is never
		// called, and this is a no-op (ADR 0025).
		ExecRoot:   daemons.ExecRoot,
		NestCgroup: nestCgroup,
	}
	if envOr(envEnableDind, "true") == "true" {
		wg.Go(func() {
			if err := daemon.Run(ctx); err != nil {
				log.Warn("the dockerd supervisor stopped", "err", err)
			}
		})
		if err := daemon.WaitReady(ctx); err != nil {
			// Not fatal. A workspace that serves without a daemon lets someone
			// log in and see what went wrong, which beats a container that
			// exits and takes the evidence with it.
			log.Warn("serving anyway", "err", err)
		}
	}

	// With a daemon per account the shared `docker` group must go: it grants
	// a socket that reaches the PARENT daemon, which holds every account's
	// dind. Revoke covers the accounts that already exist, which on an
	// upgraded workspace is all of them.
	provisioner := &accounts.UnixProvisioner{
		Groups: groupsFor(perUserDind),
		Prefix: envOr(envAccountPrefix, accounts.DefaultPrefix),
	}
	if perUserDind {
		provisioner.Revoke = []string{"docker"}
	}

	store := accounts.New(keysDirs, enrolledDir, stateDir, mapping,
		provisioner, logger("accounts"))
	store.Shell = envOr(envShell, "/bin/bash")
	store.ProvisionObserved = agentMetrics.observeProvision
	if err := store.CheckWritable(); err != nil {
		log.Warn("this workspace cannot store keys; serving anyway", "err", err)
	}

	if err := ensureGroups(perUserDind); err != nil {
		log.Warn(err.Error())
	}

	wg.Go(func() {
		poll := time.Duration(envInt(envPollSecs, 60)) * time.Second
		if err := store.Watch(ctx, poll); err != nil {
			log.Warn("the account watcher stopped", "err", err)
		}
	})

	hostKeys, err := loadHostKeys(hostKeyDir)
	if err != nil {
		return err
	}

	// THE one place the mode is chosen; everything downstream asks the resolver
	// (daemons.Targets) and is told.
	//
	// The mounts are parsed in BOTH modes: per-account it also performs them,
	// shared it only declares what the workspace's own daemon already has
	// (ADR 0041).
	extraMounts, err := daemons.ParseMounts(os.Getenv(envDindMounts))
	if err != nil {
		return fmt.Errorf("%s: %w", envDindMounts, err)
	}
	if missing := daemons.MissingSources(extraMounts, func(p string) error {
		_, err := os.Stat(p)
		return err
	}); len(missing) > 0 {
		return fmt.Errorf("%s: %s is not on this machine", envDindMounts, missing[0].Source)
	}
	if !perUserDind {
		for _, m := range daemons.UnmountedRemaps(extraMounts) {
			log.Warn("a shared daemon mounts nothing, so only the source is offered to binds",
				"source", m.Source, "ignored-destination", m.Destination)
		}
	}
	daemonPaths := daemons.DaemonPaths(extraMounts, perUserDind)
	if len(daemonPaths) > 0 {
		log.Info("binds may name the daemon's own paths", "paths", strings.Join(daemonPaths, ","))
	}

	targets := daemons.Shared("")
	// The image an account's daemon runs, which pruning keeps; empty means the
	// default, or no daemon per account.
	var dindImage string
	var manager *daemons.Manager
	if perUserDind {
		// The id identifies THIS workspace across redeploys, which a container
		// id cannot. Without it the daemons are still labelled as ours, just
		// not as ours-in-particular, so two workspaces sharing a parent daemon
		// would adopt each other's.
		id, err := daemons.WorkspaceID(stateDir)
		if err != nil {
			return err
		}

		if len(extraMounts) > 0 {
			log.Info("per-account daemons get extra mounts", "count", len(extraMounts))
		}

		// Inherited from the workspace's own dockerd unless overridden; see
		// daemons.StorageDriverFrom.
		storage := os.Getenv(envDindStorage)
		if storage == "" {
			storage = daemons.StorageDriverFrom(dockerdArgs)
			if storage != "" {
				log.Info("per-account daemons inherit a storage driver", "driver", storage)
			}
		}

		// The workspace's OWN image by default, for the reason on
		// daemons.DefaultImage. elevate sets WORKSPACE_IMAGE from the container
		// it inspected; a deployment that does not elevate sets it in the stack
		// file; without either the stock image is used.
		image := envOr(envDindImage, os.Getenv(elevate.ImageEnv))
		dindImage = image
		if image != "" {
			log.Info("per-account daemons run an image", "image", image)
		}

		manager = &daemons.Manager{
			ReadyTimeout: readySeconds(log),
			Options: daemons.Options{
				Workspace:     id,
				Image:         image,
				StorageDriver: storage,
				Mounts:        extraMounts,
			},
			Log:          logger("daemons"),
			StartSeconds: agentMetrics.daemonStartSeconds,

			// The store is the authority on an account's uid: it allocated it,
			// and it knows the unix user behind the name. Asking the passwd
			// file for the ACCOUNT name would find nothing now that the unix
			// user is prefixed.
			IDs: func(account string) (int, int, error) {
				a, ok := store.Lookup(account)
				if !ok {
					return 0, 0, fmt.Errorf("no such account: %s", account)
				}
				return a.UID, a.GID, nil
			},
		}
		targets = manager
		log.Info("each account gets its own docker daemon", "workspace", id)

		// Before serving, so no account meets a daemon this agent has not
		// taken ownership of. See Manager.Adopt.
		if n, err := manager.Adopt(ctx); err != nil {
			log.Warn("could not adopt existing daemons", "err", err)
		} else if n > 0 {
			log.Info("adopted running daemons from a previous run", "count", n)
		}
	} else {
		// A workspace that has run with WORKSPACE_PER_USER_DIND=true still has
		// those daemons, and nothing here routes to them. See StopStrays.
		//
		// The id is read and never created: without one this workspace has
		// never run a per-account daemon, so there is nothing to find.
		if id, ok := daemons.KnownWorkspaceID(stateDir); ok {
			strays := &daemons.Manager{
				Options: daemons.Options{Workspace: id},
				Log:     logger("daemons"),
			}
			if n, err := strays.StopStrays(ctx); err != nil {
				log.Warn("could not check for per-account daemons left running", "err", err)
			} else if n > 0 {
				log.Info("stopped per-account daemons this mode does not use", "count", n)
			}
		}
	}

	// One port per MACHINE rather than per account (ADR 0029). The uid still
	// decides the first, so a workspace reached from one computer is on the
	// port it always was and allocates nothing.
	ports := &accounts.Ports{
		Dir:     stateDir,
		Mapping: mapping,
		// An account that exists is entitled to the port its uid derives,
		// whether or not it has ever connected, so an allocation must not take
		// it. Asked of the store rather than remembered, because accounts come
		// and go while this file does not.
		Reserved: func(uid int) bool {
			for _, a := range store.List() {
				if a.UID == uid {
					return true
				}
			}
			return false
		},
		// The port a machine's volumes were built for; see Ports.Preferred.
		//
		// Ensure, where the other info queries deliberately use Lookup. Those
		// fill in fields that are displayed, so an unavailable daemon costs a
		// dash on a table; this one is ACTED UPON and a wrong answer costs
		// somebody their volumes. Reached only for a machine the record has
		// forgotten, so the wait is paid once and never on an ordinary connect.
		Preferred: func(account, client string) (int, error) {
			ctx, cancel := context.WithTimeout(context.Background(), preferredPortTimeout)
			defer cancel()

			return dockercli.ClientPorts{
				Host: func(account string) (string, error) {
					target, err := targets.Ensure(ctx, account)
					return target.Host, err
				},
			}.For(ctx, account, client)
		},
	}

	// Union mounts for delegated shares (ADR 0044). Self is how the agent runs
	// itself again, since the union is served by a child; see core-agent/union.
	// os.Executable is right here: CLAUDE.md's self.go rule is the client's,
	// for Termux, and the agent runs in a container.
	self, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locating this binary, which serves union mounts: %w", err)
	}
	unionManager := &unions.Manager{
		Self:    self,
		Volumes: dockercli.RawVolumes{},
		Log:     logger("unions"),
	}

	cleaner := &ephemeral.Cleaner{
		Targets:    targets,
		Docker:     dockercli.RunObjects{},
		Unions:     unionManager,
		Containers: cleanContainers,
		Removed:    agentMetrics.removed,
		Kept:       agentMetrics.kept,
		Log:        logger("ephemeral"),
	}
	// Restored before serving, so a run reattaching finds its port. Kept for
	// every account, since a run recorded under an earlier setting still has
	// to expire.
	runs := &ephemeral.Registry{
		Ports:        ports,
		Max:          maxRuns,
		Grace:        grace,
		Cleanup:      cleaner.Clean,
		Dir:          stateDir,
		Log:          logger("ephemeral"),
		Refused:      agentMetrics.runsRefused,
		Sweeps:       agentMetrics.sweeps,
		SweepSeconds: agentMetrics.sweepSeconds,
	}
	if perUserDind {
		runs.Enrolled = sshd.Enrolled(store)
	}
	if err := runs.Restore(); err != nil {
		log.Warn("could not restore the ephemeral runs", "err", err)
	}
	wg.Go(func() { runs.Run(ctx) })

	tokenStore := &tokens.Store{Dir: tokensDirFor(stateDir)}
	wg.Go(func() { sweepTokens(ctx, tokenStore, log) })

	if pruneCfg.enabled() {
		keep := []string{cmp.Or(dindImage, daemons.DefaultImage)}
		pr := &pruner{
			cfg:     pruneCfg,
			targets: targets,
			accounts: func() []string {
				var names []string
				for _, a := range store.List() {
					names = append(names, a.Name)
				}
				return names
			},
			docker:    dockercli.Pruning{},
			measure:   statfs,
			now:       time.Now,
			dir:       filepath.Join(stateDir, "prune"),
			keep:      keep,
			reclaimed: agentMetrics.observePruned,
			log:       logger("prune"),
		}
		log.Info("pruning unused images and build cache", "after", pruneCfg.After,
			"above", pruneCfg.Above, "containers", pruneCfg.Containers, "volumes", pruneCfg.Volumes)
		wg.Go(func() { pr.run(ctx) })
	} else {
		log.Info("pruning is off", "vars", envPruneAfter+","+envPruneAbove)
	}

	server, err := sshd.New(sshd.Config{
		Addr:     addr,
		HostKeys: hostKeys,
		Accounts: store,
		Mapping:  mapping,
		Ports:    ports,
		Daemons:  targets,
		Version:  version,
		Unions:   unionManager,

		DaemonPaths:     daemonPaths,
		Ephemeral:       ephemeralSet,
		Runs:            runs,
		Tokens:          tokenStore,
		Admins:          admins,
		AdminOnlyTokens: !userTokens,
		Metrics: sshd.Metrics{
			Redemptions:       agentMetrics.redemptions,
			RedemptionSeconds: agentMetrics.redemptionSeconds,
			LimiterRejections: agentMetrics.limiter,
			RunsRefused:       agentMetrics.runsRefused,
		},
		Log: logger("sshd"),
	})
	if err != nil {
		return err
	}

	if metricsLn != nil {
		agentMetrics.gauges(runs, ephemeralSet, server, manager)
		agentMetrics.reg.Process()
		stopMetrics := agentMetrics.reg.Serve(metricsLn, func(err error) {
			log.Warn("the metrics listener stopped", "err", err)
		})
		defer stopMetrics()
		log.Info("metrics on http://" + metricsLn.Addr().String() + "/metrics")
	}

	serveErr := make(chan error, 1)
	wg.Go(func() { serveErr <- server.Serve(ctx) })

	// A second listener for the same SSH server, so a reverse proxy can front
	// the workspace (ADR 0034). Disabled by setting --ws-addr to "".
	//
	// Closed by hand on every way out: server.Close misses a listener that
	// ServeListener has not registered yet, and wg.Wait then waits forever.
	closeWS := func() {}
	if wsAddr != "" {
		ws, err := wslisten.New(wsAddr, logger("wslisten"))
		if err != nil {
			stop()
			wg.Wait()
			return fmt.Errorf("serving the websocket on %s: %w", wsAddr, err)
		}
		closeWS = func() { _ = ws.Close() }

		log.Info("websocket listening on " + ws.Addr() + " (any path)")
		wg.Go(func() {
			if err := server.ServeListener(ws.Listener); err != nil {
				log.Warn("the websocket listener stopped", "err", err)
			}
		})
	}

	select {
	case <-ctx.Done():
		log.Info("shutting down")
	case err := <-serveErr:
		if err != nil {
			// The SSH port could not be bound. The server's own shutdown is
			// armed only once it has a listener, so it is closed here.
			stop()
			_ = server.Close()
			closeWS()
			wg.Wait()
			return err
		}
	}

	_ = server.Close()
	closeWS()
	_ = daemon.Stop()
	wg.Wait()
	return nil
}

// groupsFor is the groups an account is in, and the groups the workspace
// creates. Stated in both modes, because membership is reconciled to it on
// every pass: an empty list would mean "reconcile to nothing" rather than
// "leave alone".
//
// With a daemon per account, `docker` is neither: nothing should be in it. It
// may still EXIST on an upgraded workspace, since the image or an earlier run
// made it, which is why accounts are revoked from it rather than the group
// being assumed absent.
func groupsFor(perUserDind bool) []string {
	if perUserDind {
		return []string{"workspace"}
	}
	return []string{"docker", "workspace"}
}

// ensureGroups creates the groups accounts are added to.
func ensureGroups(perUserDind bool) error {
	for _, group := range groupsFor(perUserDind) {
		if err := addGroup(group); err != nil {
			return fmt.Errorf("creating group %s: %w", group, err)
		}
	}
	return nil
}

// loadHostKeys reads the workspace's host keys, generating them on first run.
//
// Kept on the state volume so clients do not get a changed-host-key warning
// every time the container is recreated, which they would learn to click
// through, which is worse than not warning at all.
func loadHostKeys(dir string) ([]ssh.Signer, error) {
	var signers []ssh.Signer

	path := filepath.Join(dir, "ssh_host_ed25519_key")
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		if data, err = generateHostKey(path); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, fmt.Errorf("reading host key: %w", err)
	}

	signer, err := ssh.ParsePrivateKey(data)
	if err != nil {
		return nil, fmt.Errorf("parsing host key %s: %w", path, err)
	}
	return append(signers, signer), nil
}

func generateHostKey(path string) ([]byte, error) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generating host key: %w", err)
	}
	block, err := ssh.MarshalPrivateKey(priv, "remote-docker workspace")
	if err != nil {
		return nil, fmt.Errorf("marshalling host key: %w", err)
	}
	encoded := pem.EncodeToMemory(block)

	// `token create` may race a first `serve` here. Linking a complete file
	// into place fails if a key is already there, and then that key wins, so
	// an invite never pins a key the agent is not serving.
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
	if err != nil {
		return nil, fmt.Errorf("writing host key: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = tmp.Write(encoded)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return nil, fmt.Errorf("writing host key: %w", err)
	}
	if err := os.Link(tmp.Name(), path); errors.Is(err, fs.ErrExist) {
		return os.ReadFile(path)
	} else if err != nil {
		return nil, fmt.Errorf("writing host key: %w", err)
	}
	return encoded, nil
}

// sweepTokens deletes expired tokens hourly, so a listing shows what can
// still be redeemed.
func sweepTokens(ctx context.Context, store *tokens.Store, log *slog.Logger) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		if _, err := store.Sweep(); err != nil {
			log.Warn("could not sweep the enrolment tokens", "dir", store.Dir, "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func envOr(name, fallback string) string { return cmp.Or(os.Getenv(name), fallback) }

// defaultStateDir is where the agent keeps its state unless WORKSPACE_STATE_DIR
// says otherwise, for the serving agent and `daemons` alike.
const defaultStateDir = "/etc/workspace"

// readySeconds reads WORKSPACE_DAEMON_READY_TIMEOUT.
//
// Read once at startup and complained about once: re-reading it per request
// would put that warning in front of every docker command. Anything unusable
// falls back to the default rather than refusing to serve, as the rest of
// these settings do.
func readySeconds(log *slog.Logger) time.Duration {
	raw := os.Getenv(envDindReady)
	if raw == "" {
		return 0
	}

	secs, err := strconv.Atoi(raw)
	if err != nil || secs <= 0 {
		log.Warn("ignoring an unusable daemon-ready timeout",
			"var", envDindReady, "value", raw, "using", daemons.DefaultReadyTimeout)
		return 0
	}

	d := time.Duration(secs) * time.Second
	log.Info("a cold daemon has this long to answer", "var", envDindReady, "timeout", d)
	return d
}

// accountSet reads a comma-separated list of accounts from the variable env,
// such as WORKSPACE_EPHEMERAL_ACCOUNTS. Each name is folded as a key file's
// is, so it names the account that file enrols; a name nothing can be derived
// from refuses the start rather than being dropped.
func accountSet(env, raw string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, field := range commaList(raw, nil) {
		name, err := workspace.AccountName(field)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", env, err)
		}
		out[name] = true
	}
	return out, nil
}

// commaList is the non-empty fields of a comma-separated list, or fallback for
// none.
func commaList(raw string, fallback []string) []string {
	var out []string
	for field := range strings.SplitSeq(raw, ",") {
		if field = strings.TrimSpace(field); field != "" {
			out = append(out, field)
		}
	}
	if len(out) == 0 {
		return fallback
	}
	return out
}

// ephemeralLimits reads WORKSPACE_EPHEMERAL_MAX_CLIENTS and
// WORKSPACE_EPHEMERAL_GRACE. Unset is the default; anything else unusable
// refuses the start, naming the variable.
func ephemeralLimits(maxRaw, graceRaw string) (int, time.Duration, error) {
	maxRuns, grace := ephemeral.DefaultMax, ephemeral.DefaultGrace
	if maxRaw != "" {
		n, err := strconv.Atoi(maxRaw)
		if err != nil || n < 1 {
			return 0, 0, fmt.Errorf("%s: %q is not a count of at least 1", envEphemeralMax, maxRaw)
		}
		maxRuns = n
	}
	if graceRaw != "" {
		d, err := parseDuration(graceRaw)
		if err != nil || d <= 0 {
			return 0, 0, fmt.Errorf("%s: %q is not a positive duration, such as 2m or 1d", envEphemeralGrace, graceRaw)
		}
		grace = d
	}
	return maxRuns, grace, nil
}

// envBool reads a true/false variable: unset is `unset`, and anything
// strconv.ParseBool does not take refuses the start, naming the variable.
func envBool(name, raw string, unset bool) (bool, error) {
	if raw == "" {
		return unset, nil
	}
	switch raw {
	case "on":
		return true, nil
	case "off":
		return false, nil
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("%s: %q is not on, off, true or false", name, raw)
	}
	return v, nil
}

func envInt(name string, fallback int) int {
	if v := os.Getenv(name); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return fallback
}

// logger prefixes messages so the container log says which part spoke. The
// prefix is an ordinary slog attribute, rendered by logx.Handler, so there is
// no second logging concept to keep in step.
func logger(component string) *slog.Logger {
	return logx.Logger(os.Stderr, "", true).With(logx.ComponentKey, component)
}
