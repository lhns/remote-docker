// Package session wires the client's parts into one live connection to a
// workspace: the SSH transport, the NFS export behind a reverse forward, the
// Docker API proxy, and the port forwards. The endpoint stays bound; the
// connection behind it opens on first use and is released when idle.
package session

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lhns/remote-docker/client/internal/config"
	"github.com/lhns/remote-docker/client/internal/ports"
	"github.com/lhns/remote-docker/client/internal/proxy"
	"github.com/lhns/remote-docker/client/internal/rewrite"
	"github.com/lhns/remote-docker/core-client/fswatch"
	"github.com/lhns/remote-docker/core-client/nfsserve"
	"github.com/lhns/remote-docker/core-client/tunnelclient"
	"github.com/lhns/remote-docker/core/logx"
	"github.com/lhns/remote-docker/core/tunnel"
	"github.com/lhns/remote-docker/core/workspace"
	"github.com/lhns/remote-docker/dircache"
)

// Options configure a session.
type Options struct {
	Config config.Config

	// Endpoint overrides where the Docker API is served locally.
	Endpoint string

	// IdleTimeout is how long the workspace connection may sit unused before
	// being released. Zero uses DefaultIdleTimeout; negative never releases.
	IdleTimeout time.Duration

	Role Role

	// RunID joins the run the background session already is (ADR 0050), so a
	// one-off query is the same client. Empty mints this process's own.
	RunID string

	// Watch replays this machine's filesystem changes into the workspace
	// (ADR 0016). Off by default.
	Watch        workspace.Watch
	WatchBudget  int
	WatchExclude []string

	// Mode is what a share gets on each axis the mount left unset, and
	// ModePaths overrides it per directory (ADR 0042).
	Mode      workspace.Mode
	ModePaths map[string]workspace.Mode

	// PosixSource reports the POSIX path a shell may have rewritten a bind
	// source into. Nil except on Windows.
	PosixSource func(source string) string

	// Version is this build, reported to a client checking for a mismatch.
	Version string

	Log *slog.Logger
}

// Role is what a session is for.
type Role int

const (
	// Query only asks, as `status` and `gc` do, and is silent. It must not bind
	// the endpoint (a Windows pipe bind excludes, so `status` could not run
	// beside a session) nor export files (it would take the reverse-tunnel
	// port a real session needs).
	Query Role = iota

	// Host is what `start` runs: it binds the endpoint, exports, forwards
	// ports and narrates. It fails outright when the export port is taken.
	Host
)

// hosting is the one question asked of a Role, so its behaviours cannot
// disagree.
func (r Role) hosting() bool { return r == Host }

func (r Role) String() string {
	if r == Host {
		return "host"
	}
	return "query"
}

// DefaultIdleTimeout is how long an unused connection is kept.
const DefaultIdleTimeout = time.Minute

// Session serves the local Docker endpoint for one workspace.
type Session struct {
	Endpoint string

	opts     Options
	listener net.Listener
	proxy    *proxy.Proxy

	// registry, nfs and watch outlive every connection. nfs above all: the
	// kernel keeps presenting the handles it was given, so a server rebuilt per
	// connection leaves every running container with "Stale file handle" on a
	// mount that looks fine (test/nfs-resilience.sh section 10).
	registry *nfsserve.Registry
	nfs      *nfsserve.Server

	// guard outlives every connection too: a volume ensured just before a
	// reconnect must still be spared by the collector the new one runs.
	guard *rewrite.Guard

	// runID is minted once, so every reconnect is the same run (ADR 0050). It
	// leaves this process only in the run request and on the local control
	// endpoint, for a one-off query to join.
	runID string

	// shares and cache are nil on a query session, which restores and caches
	// nothing.
	shares *shareStore
	cache  *dircache.Cache // ADR 0044

	// hostNoGateway makes the "no host gateway" warning once per process, not
	// per reconnect; hostConnects counts connections that tried host forwards,
	// so a refusal on a later one can say the previous may still be held.
	hostNoGateway sync.Once
	// hostPorts is the list now in force: the setting at start, then whatever
	// `remote host-ports` last sent. Under hostMu.
	hostMu       sync.Mutex
	hostPorts    []int
	hostConnects atomic.Int32

	// rtt is the tunnel's last measured round trip in nanoseconds, for prefetch.
	rtt atomic.Int64

	// prefetch is the policy a mount naming none gets (ADR 0045); each share
	// carries its own.
	prefetch dircache.Policy

	// watch is nil until the first share that watches. The session's own
	// default starts it at Open; otherwise the first mount that resolves to
	// watching does (Rewriter.StartWatcher), and so does the restore of a
	// share that watched.
	watchMu     sync.Mutex
	watch       *fswatch.Watcher
	watchClosed bool

	started    time.Time
	notifyOnce sync.Once

	gate *connGate[*liveConn]

	stopped  chan struct{}
	stopOnce sync.Once

	// dormant is set by Standby and cleared by the next request.
	dormantMu sync.Mutex
	dormant   bool

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	once   sync.Once

	// closing stops serving the endpoint and runs write-back's last round,
	// once, at the start of Close.
	closing sync.Once
}

// liveConn is everything that exists only while connected.
type liveConn struct {
	ssh       *tunnelclient.Client
	info      workspace.Info
	api       *proxy.APIClient
	rewriter  *rewrite.Rewriter
	nfsTunnel net.Listener
	ports     *ports.Manager

	// hostForwards is each listed host port and what became of it (ADR 0057).
	hostMu       sync.Mutex
	hostForwards []hostForward
	hostCtx      context.Context // the connection's, set at connect
	hostClosed   bool

	// clientID names this machine, or this run of an ephemeral account. Here
	// rather than on Session, which the idle sweep reads while a reconnect
	// would write it.
	clientID string

	// clockSkew is the workspace's clock minus this machine's, used to decide
	// which side wrote last in a write-back conflict (ADR 0044).
	clockSkew time.Duration

	// notify is nil when the workspace lacks it or no share watches. It is
	// opened on demand from a goroutine, so these are guarded: notifyTried
	// makes it once per connection, shut keeps a late open from outliving
	// close.
	notifyMu    sync.Mutex
	notify      io.Closer
	notifyTried bool
	shut        bool

	// cacheChan is opened on first use and again when it dies, and a workspace
	// too old for it is asked once, not per container: cacheErr says why there
	// is none. cacheMu is held across an open, so callers share one.
	cacheMu   sync.Mutex
	cacheChan *cacheChannel
	cacheErr  error

	// machine holds a local machine open; nil for a remote workspace.
	machine io.Closer

	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// Open binds the local Docker endpoint. It connects on the first request.
func Open(ctx context.Context, opts Options) (*Session, error) {
	if err := opts.Config.RequireHost(); err != nil {
		return nil, err
	}
	if opts.IdleTimeout == 0 {
		opts.IdleTimeout = DefaultIdleTimeout
	}
	if opts.Watch == workspace.WatchUnset {
		opts.Watch = workspace.WatchOff
	}
	if !workspace.ValidRunID(opts.RunID) {
		opts.RunID = workspace.NewRunID()
	}

	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))

	// go-nfs otherwise logs straight to the user's terminal.
	nfsserve.SetLogger(opts.Log)

	s := &Session{
		runID:    opts.RunID,
		opts:     opts,
		ctx:      runCtx,
		cancel:   cancel,
		stopped:  make(chan struct{}),
		registry: nfsserve.NewRegistry(defaultAttrs(opts.Config.ShareUID, opts.Config.ShareGID, opts.Config.ShareFileMask, opts.Config.ShareDirMask)),
	}
	s.guard = &rewrite.Guard{Window: rewrite.GuardWindowFromEnv(s.log())}
	ports, err := config.ParseHostPorts(opts.Config.HostPorts)
	if err != nil {
		s.log().Warn("ignoring " + err.Error())
	}
	s.hostPorts = ports
	// Set before the first share is registered, whose filesystem is built with it.
	s.registry.Log = opts.Log

	// One list for both: a directory the watcher skips but the cache fills
	// would be served stale for good.
	exclude := fswatch.ExcludesOr(opts.WatchExclude)

	if opts.Role.hosting() {
		s.shares = newShareStore(config.SharesPath(opts.Config.Name), opts.Log)
		s.registry.Restore = s.restoreShare
		s.registry.Restored = s.shareRestored
		s.registry.Recorded = s.shares.exports
		policy, err := dircache.ParsePolicy(opts.Config.Prefetch)
		if err != nil {
			return nil, fmt.Errorf("prefetch: %w", err)
		}
		s.prefetch = policy
		s.cache = &dircache.Cache{
			Store:   s.liveStore,
			Record:  newCachedStore(config.CachedPath(opts.Config.Name), opts.Log),
			Exclude: exclude,
			Budget:  dircache.Budget{Files: opts.Config.CacheFiles, Bytes: opts.Config.CacheBytes},
			Skew:    s.skew,
			Log:     opts.Log,
			Ctx:     runCtx,
			Link:    s.link,

			ChangeTime: changeTime,
		}
		s.registry.OnRead = s.cache.Touch
		s.nfs = nfsserve.New(s.registry, opts.Log)
	}

	if opts.Role.hosting() {
		// A default of off starts no watcher: the first mount to resolve to
		// watching does, or a share restored as one.
		if opts.Watch.Watching() {
			if err := s.startWatcher(); err != nil {
				cancel()
				return nil, err
			}
			s.syncWatch()
		}
		s.wg.Go(func() { s.reconcileShares(runCtx, shareReconcileInterval) })
	}

	s.gate = &connGate[*liveConn]{
		open: s.connect,
		shut: func(live *liveConn) {
			// The watches stay; what is missed meanwhile is announced on the
			// next connection.
			if w := s.watcher(); w != nil {
				w.SetSink(nil)
			}
			live.close()
		},
		busy:  s.hasLiveDependents,
		alive: func(live *liveConn) bool { return live.ssh.Alive() },
		idle:  opts.IdleTimeout,
		// An ephemeral run is held while the process lives: a release would
		// start its grace period on the workspace (ADR 0050).
		keep: func(live *liveConn) bool { return live.info.Client != "" },
		log:  opts.Log,
	}

	s.started = time.Now()
	s.proxy = &proxy.Proxy{Dialer: s, Rewriter: s, Log: opts.Log, ExplainMountFailure: s.explainMountFailure, PortView: s, AfterVolumePrune: s.collectAfterPrune}

	if opts.Role.hosting() {
		s.proxy.Control = s

		if err := s.listen(opts.Endpoint); err != nil {
			cancel()
			// The watcher holds handles the context does not.
			s.closeWatcher()
			return nil, err
		}
	} else {
		// Commands still print where the endpoint would be.
		s.Endpoint = proxy.DockerHost(opts.Endpoint)
	}

	if opts.IdleTimeout > 0 {
		s.wg.Go(s.sweepIdle)
	}
	return s, nil
}

func (s *Session) listen(endpoint string) error {
	l, err := proxy.Listen(endpoint)
	if err != nil {
		return err
	}
	s.listener = l
	s.Endpoint = proxy.DockerHost(endpoint)

	s.wg.Go(func() {
		if err := s.proxy.Serve(s.ctx, l); err != nil {
			s.log().Warn("the docker endpoint stopped", "err", err)
		}
	})
	return nil
}

// DialDocker satisfies proxy.Dialer. Every request connects through here.
func (s *Session) DialDocker(ctx context.Context) (io.ReadWriteCloser, error) {
	live, done, err := s.acquire(ctx)
	if err != nil {
		return nil, err
	}
	stream, err := live.ssh.OpenStream(workspace.DialStdioCommand)
	if err != nil {
		done()
		return nil, err
	}
	// The lease lives as long as the stream: otherwise `attach`, `exec -it` and
	// `logs -f` pin nothing, and a `logs -f` on a stopped container is cut by
	// the idle release. It also tells a stream in use from an idle keep-alive.
	return &leasedStream{ReadWriteCloser: stream, release: done}, nil
}

// leasedStream keeps a gate lease alive until the stream is closed.
type leasedStream struct {
	io.ReadWriteCloser
	release func()
	once    sync.Once
}

func (s *leasedStream) Close() error {
	err := s.ReadWriteCloser.Close()
	s.once.Do(s.release)
	return err
}

// CloseWrite forwards the half-close; hiding it loses the output of `docker
// run` without -i (ADR 0005).
func (s *leasedStream) CloseWrite() error {
	if cw, ok := s.ReadWriteCloser.(tunnel.WriteCloser); ok {
		return cw.CloseWrite()
	}
	return nil
}

// ContainerCreate satisfies proxy.Rewriter.
func (s *Session) ContainerCreate(ctx context.Context, body []byte) ([]byte, error) {
	live, done, err := s.acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	return live.rewriter.ContainerCreate(ctx, body)
}

// Info returns what the workspace reports, connecting if necessary.
func (s *Session) Info(ctx context.Context) (workspace.Info, error) {
	live, done, err := s.acquire(ctx)
	if err != nil {
		return workspace.Info{}, err
	}
	defer done()
	return live.info, nil
}

func (s *Session) acquire(ctx context.Context) (*liveConn, func(), error) {
	s.wake()
	return s.gate.acquire(ctx)
}

// Standby drops the connection and the file watches but keeps the endpoint
// bound, so any Docker client is still served and the next request rebuilds
// what this let go of.
func (s *Session) Standby() {
	s.dormantMu.Lock()
	already := s.dormant
	s.dormant = true
	s.dormantMu.Unlock()
	if already {
		return
	}

	if w := s.watcher(); w != nil {
		// Removes every root but keeps the watcher, so waking is another Sync.
		w.Sync(nil)
	}
	s.gate.sweep(s.ctx)
	s.log().Info("standing by; the endpoint stays up")
}

// wake undoes Standby, and is called on the path every request takes.
func (s *Session) wake() {
	s.dormantMu.Lock()
	was := s.dormant
	s.dormant = false
	s.dormantMu.Unlock()
	if !was {
		return
	}

	s.syncWatch()
	s.log().Info("woken by a request")
}

func (s *Session) isDormant() bool {
	s.dormantMu.Lock()
	defer s.dormantMu.Unlock()
	return s.dormant
}

// readInfo asks the workspace what it is, bounded because the caller's context
// often has no deadline.
func readInfo(ctx context.Context, client *tunnelclient.Client) (workspace.Info, error) {
	ctx, cancel := context.WithTimeout(ctx, handshakeTimeout)
	defer cancel()

	out, err := client.Run(ctx, workspace.InfoCommand)
	if err != nil {
		return workspace.Info{}, fmt.Errorf("reading workspace info: %w", err)
	}
	return workspace.ParseInfo(bytes.NewReader(out))
}

// defaultAttrs is what every file in a share reports (ADR 0046): root unless
// the user named another owner, and nothing masked unless the user named a mask.
func defaultAttrs(uid, gid uint32, fmask, dmask fs.FileMode) nfsserve.Attrs {
	a := nfsserve.DefaultAttrs
	a.UID, a.GID = uid, gid
	a.FileMask, a.DirMask = fmask, dmask
	// Windows has no execute bit, so without this nothing on a share runs.
	a.AlwaysExecutable = runtime.GOOS == "windows"
	return a
}

func (s *Session) log() *slog.Logger {
	return logx.Or(s.opts.Log)
}

// link is the round trip for the prefetch policy; the cache measures bandwidth
// itself.
func (s *Session) link() dircache.Link {
	return dircache.Link{RTT: time.Duration(s.rtt.Load())}
}
