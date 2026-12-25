# CLAUDE.md

Project context for Claude Code. Read `docs/adr/` for why the architecture is
what it is — each record states a decision, what forced it, and what it costs.
`DESIGN.md` is the original shell-era design brief, retained for history and
superseded by ADRs 0001–0003.

## What this is

`remote-docker` is a single Go binary that makes a remote Docker-in-Docker
container behave like a local Docker installation. It embeds an SSH client, an
NFSv3 server, a Docker API proxy and the Docker CLI itself, so nothing has to
be installed on the machine using it.

Your directories are genuinely mounted into the containers — not copied, not
synced — from anywhere on the machine, not only the working directory. Bind
mounts are rewritten into NFS-backed volumes the workspace daemon mounts for
itself. Published ports become reachable locally as containers start.

## Layout

```
THE REPO ROOT IS NOT A MODULE, deliberately. `go build ./...` here fails
outright, where a module at the root would instead let it pass while compiling
almost none of the repository.

core/go.mod              THE SHARED MODULE (ADR 0021). No third-party
                         dependency at all: its go.mod has no require, and
                         nothing may add one.
  workspace/             THE NAMES AND NUMBERS both ends derive: share ids,
                         export paths, volume names, mount options, labels,
                         uid<->port, this machine's id, and the workspace-info
                         handshake. Imported by both binaries
  tunnel/                THE AGREEMENT (ADR 0021): the one bidirectional copy
                         and the one answer to what half-closing means, plus
                         the names both ends speak. Imports no SSH library --
                         the two implementations live with the ends that run
                         them, in core-client/ and core-agent/.
  logx/                  the one log handler, so both look the same. PUBLIC,
                         not internal/: every module imports it, and under
                         core/internal/ Go would let only core/ reach it.
  notify/                THE CHANGE CHANNEL: its name, its version, its frames
  cache/                 THE CACHE CHANNEL: its name, its version, its frames,
                         its codecs and the tar its payload carries. A protocol
                         package holds the whole agreement -- the name and the
                         version it negotiates cannot sit in two packages
  enrol/                 ENROLLING A KEY WITH A TOKEN (ADR 0051): the +token:
                         login, the banner, workspace-redeem and its frames,
                         the token and invite codecs; and workspace-enrol,
                         account management, and its frames (ADR 0053)

dircache/go.mod          THE CACHE ENGINE, and nothing it caches WITH. Fill a
                         local copy of a tree in a bounded order, invalidate
                         what changes here, carry the consumer's writes back --
                         naming no transport and no storage, which is the
                         membership test. A module rather than a package
                         because a module is the only thing that can REFUSE a
                         dependency, and this one has NONE: no third party, and
                         not this repository either. Its go.mod has no require
                         at all. The change and event types live in types.go
                         rather than being imported, and the caller converts
                         (client/internal/session/cacheobserver.go), which
                         costs two field-for-field copies and is the whole
                         price (ADR 0021, ADR 0044). Checkable in one command:
                           go list -deps ./... | grep -v '^github.com/lhns/remote-docker/dircache' | grep -E '\.[^/]+/'
                         must print nothing. The union, the tar, the codec and
                         the wire format are all on the other side of Store.
                         docs/caching.md is what it is FOR.

machine/go.mod           PROVISIONING A WORKSPACE ON THIS MACHINE, and its
                         lifecycle (ADR 0026): a WSL distribution or a Hyper-V
                         VM, created, located, held open, destroyed, and the
                         rootfs it is built from. A module because a module is
                         the only thing that can REFUSE a dependency (ADR 0021).
                         Third parties are fine here -- go-containerregistry
                         turns the workspace image into a rootfs -- and THIS
                         REPOSITORY is what it refuses, which is the membership
                         test:
                           go list -deps ./... | grep 'lhns/remote-docker' | grep -v '/machine'
                         must print nothing, and membership_test.go asserts the
                         same thing over the source so the windows-tagged files
                         are covered too. It does NOT shrink the client binary:
                         client imports it either way. What the boundary buys is
                         that the leaf stays a leaf.
                         Its windows-tagged files are executed in ONE place, the
                         `test (windows)` job of ci.yml, so `machine` must stay
                         in that job's subset.
                         broker*.go: THE HYPER-V SERVICE (ADR 0055), a SYSTEM
                         Windows service that makes machines for users who are
                         not administrators, and the pipe client that asks it.
                         The service's logic is untagged and tested everywhere;
                         `broker_windows.go` has the pipe, the SID and the group.

core-client/go.mod       YOUR OWN MACHINE, minus Docker. 0 docker packages in
                         its graph, against the client's 191 -- which is the
                         claim this whole split was for, and it is measured.
  tunnelclient/          dialling the tunnel: sessions, streams, both forwards,
                         and the WebSocket transport for reaching a workspace
                         behind a reverse proxy (ADR 0034). Given a signer and a
                         host key rule; decides neither.
  nfsserve/              in-process NFSv3 server, virtual export namespace
  fswatch/               watches shared dirs on three platforms, budget,
                         excludes, overflow
  keys/                  the keypair and known_hosts: this machine's identity

client/go.mod            the client module: THE GLUE. docker/cli, buildx
  cmd/remote-docker/     the client binary, whose root command IS the Docker
                         CLI; ours lives under `remote` (ADR 0024)
  internal/
    config/              settings precedence, state paths
    proxy/               Docker API proxy + a small API client of our own
    rewrite/             binds -> NFS volumes, owner labelling, volume GC
    session/cached.go    what each fill sent, across sessions, so a deletion
                         made while nothing ran can be taken out of the cache
    ports/               published ports -> local forwards. Stays glue whole:
                         its manager is keyed on container ids throughout, and
                         the generic forward is already tunnelclient's
    endpointtest/        an endpoint a test may bind, in the platform's spelling
    session/             wires the above into one live connection, dials the
                         tunnel, and holds the enrolment hint -- the one part
                         of authentication that is this project's policy

core-agent/go.mod        THE WORKSPACE SIDE, minus Docker. Reaches none of
                         dockercli, daemons, supervise or elevate, and that
                         is the whole membership test.
  tunnelserver/          answering the tunnel: the forwarding protocol, given
                         who may bind what and which namespace it goes in.
  accounts/              one unix account per enrolled key, and the ports
  tokens/                single-use enrolment tokens: mint, claim by rename,
                         expiry, and the global failure limiter (ADR 0051)
  replay/                replays the client's changes as real syscalls
  nofollow/              resolve a path below a trusted directory with no link
                         followed in any component (Linux; the poker and the
                         union probes)
  netns/                 run a function inside another process's netns
                         (an empty path means this one -- ADR 0019)
  union/                 the cache over the live export: mounting it,
                         adopting one already serving, releasing it (ADR 0044)
  wslisten/              the same SSH server, reached over a WebSocket. Serves
                         ws and NEVER TLS: the proxy terminates that

agent/go.mod             the agent module: THE GLUE. 5 direct third-party
                         requires, 28 go.sum lines (2026-09-06; re-check with
                         `wc -l agent/go.sum`)
  cmd/remote-dockerd/    the server agent (ADR 0010)
  internal/
    sshd/                the SSH server: auth, sessions, and the forwarding
                         POLICY core-agent/tunnelserver asks. Its session
                         handling is docker all the way down and stays here.
    supervise/           starts and watches the workspace's own dockerd
    elevate/             relaunch privileged, for Swarm (ADR 0013)
    daemons/             a dockerd per account, and the one resolver both
                         modes answer through (ADR 0019)
    dockercli/           the one way this side runs the docker binary, and
                         the volume lookup core-agent/replay asks for
    unions/              the union mounts behind delegated shares (ADR 0044):
                         the Docker glue around core-agent/union
    ephemeral/           an ephemeral account's runs: their grace period,
                         their limit, their ports and their cleanup (ADR 0050)
    metrics/             Prometheus text format with the stdlib, on an opt-in
                         listener of its own (ADR 0054)
    prune/               what to remove from a daemon and the record of when
                         images were last in use: pure, table-tested (ADR 0056)

image/                   the workspace container (Dockerfile only)
installer/windows/       the MSI (ADR 0048). A .wxs and a build.ps1, no code of its
                         own: the optional Hyper-V workspace runs this program's
                         hidden commands as custom actions (ADR 0048 amendment).
                         Built ON WINDOWS: WiX loads on Linux and then says its
                         behaviour is undefined, and means it. `docker.exe` is
                         a Feature and a DuplicateFile, so the payload ships
                         once
deploy/                  compose, swarm, and the systemd unit for a VM
                         workspace (ADR 0025)
charts/                  the Helm chart, for the same agent on Kubernetes
                         (ADR 0035). One privileged pod and two volumes per
                         replica, each replica its own workspace, an ingress
                         in front of the WebSocket port
test/probes/go.mod       the integration suites' instruments (watchprobe,
                         pokeprobe, udpecho, fsprobe). Its own module because
                         in core/ it was the ONLY reason that module -- the
                         one every other module imports -- had a dependency at
                         all. Linked into nothing and shipped in nothing.
docs/adr/                architecture decision records
```

## Build and test

```bash
# EIGHT MODULES (ADR 0021), and `./...` stops at a module boundary,
# so the loop is the only thing that covers the repository. Running it at the
# root fails outright, which is the point: there is no module there to build.
for m in ./core ./dircache ./machine ./agent ./core-agent ./core-client ./client ./test/probes; do (cd $m && go build ./... && go test ./...); done

# lint, ten passes: one per module, plus the agent AND core-agent under
# Linux. Both carry Linux-only files -- session handling, netns, the unix
# provisioner, the inotify poker -- which a lint on the development machine
# does not see at all. CI does, and will fail on what you did not lint.
for m in ./core ./dircache ./machine ./agent ./core-agent ./core-client ./client ./test/probes; do (cd $m && golangci-lint run ./...); done
for m in agent core-agent; do (cd $m && GOOS=linux golangci-lint run ./... && CGO_ENABLED=0 GOOS=linux go build ./...); done

# gofmt is a SEPARATE CI step and golangci-lint here does not cover it. It bites
# after a scripted import rewrite: changing the text of an import without moving
# it leaves the block unsorted, which compiles and tests clean.
gofmt -l .   # must print nothing

# the client
(cd client && go build -o ../remote-docker ./cmd/remote-docker)

# what a built binary has to BE, which is all CI can assert about the two
# targets it cannot run. Android must link bionic or it resolves nothing;
# Linux must link nothing or it stops working on musl (ADR 0023, ADR 0004).
bash test/elf.sh android dist/remote-docker-android_android_arm64/remote-docker
bash test/elf.sh linux   dist/remote-docker_linux_arm64/remote-docker

# every module linked into a released binary, with its licence text. Run by
# .goreleaser.yaml before any build, so an archive cannot ship without it, and
# generated rather than committed because it is derived from go.sum. It FAILS
# on a module with no licence file, which is a question rather than an omission.
bash scripts/third-party-notices.sh

# Building the android target AT ALL now needs an NDK, since it is the one
# target with cgo. CI has one already; a machine without one fails naming CC.
ANDROID_NDK_HOME=/path/to/ndk GOOS=android GOARCH=arm64 goreleaser build \
  --single-target --snapshot --clean --id remote-docker-android

# end to end -- needs docker and a kernel with NFS client support
bash test/integration.sh

# how fast a mounted directory is, per consistency mode per shaped link. Not a
# gate and not on a push: it reports numbers, takes half an hour, and is what a
# claim about speed has to come from. Run it from the `bench` label on a pull
# request, or workflow_dispatch once it is on main.
bash test/bench.sh

# whether the workspace could run without a privileged pod: user namespaces,
# kernel NFS from them, FUSE, rootless engines, per Pod Security tier on a bare
# runner and a kind cluster. RECORDS answers and never asserts, so no row turns
# it red. Run it from the `probe-unprivileged` label on a pull request (the table
# is in the job summary), or workflow_dispatch once it is on main.
bash test/unprivileged-probe.sh

# the Windows MSI. ON WINDOWS, and it is the one thing here that cannot be
# built anywhere else (ADR 0048). The version must be major.minor.build, which
# is what an MSI compares; build.ps1 refuses anything else rather than
# truncating it into an upgrade that never fires.
dotnet tool install --global wix --version 5.0.2
wix extension add -g WixToolset.UI.wixext/5.0.2
wix extension add -g WixToolset.Util.wixext/5.0.2
installer/windows/build.ps1 -Version 0.6.0 -Arch x64 `
  -Binary dist/windows_amd64/remote-docker.exe `
  -Out dist/msi/remote-docker_0.6.0_windows_amd64.msi

# the chart, in eight seconds and without a cluster
helm lint charts/remote-docker-workspace
helm template ws charts/remote-docker-workspace --kube-version 1.29.0 --set ingress.host=ws.example | kubeconform -strict -
```

`go.work` ties the eight together, and being committed, it is what every CI
step resolves through too. So a missing `require` builds everywhere except the
image build, which copies no `go.work`, and `ci.yml`'s `GOWORK=off` step, which
exists to fail on it first. Locally: `GOWORK=off go list -C <module> -deps -test ./...`.
`image/Dockerfile` copies the module trees it needs by name, so a new module the
agent imports must be added there or the image build fails on it alone. CI reads
its Go version from `core/go.mod`, and `.goreleaser.yaml` tidies in `core/`:
both used to name a root `go.mod` that no longer exists.

Lint is installed with the project's own toolchain
(`go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest`),
because the GitHub action's pinned binary is built against an older Go and
refuses a module targeting a newer one.

## The development constraint that shapes everything

**There is no Docker and no WSL on the development machine.** That is the
premise of the project, and it applies to building it too. So:

- Unit tests must run without a daemon, and they do — including a full NFSv3
  conversation against a real NFS client over a real socket, and the proxy
  against real HTTP framing.
- **CI is the only integration environment.** The first time any change meets
  a real dind daemon or a real kernel NFS mount is on a GitHub runner.
- Batch work locally and verify end to end in CI, rather than iterating there.
  A round trip is minutes.

## Invariants — break these and things fail quietly

- **`core` is the contract, and only the contract.** A type goes in it if both
  binaries must *agree* on it, not merely if both use it. The module is one step
  wider and no wider: something goes there if both binaries must behave the
  *same way*, which is true of the log handler and of half-closing a stream, and
  not of an env-var helper. The uid→port formula lives there because it used to
  live in two shell scripts and drifting copies presented as a network fault.
- **A protocol package holds the WHOLE agreement** (ADR 0021): its channel name,
  its version, its frames and its payload format. `core/notify` and `core/cache`
  are each one protocol entire. This is a rule because it was broken five times
  -- a channel name sat in `core/tunnel` while the version it negotiates sat in
  `core/workspace`, and nothing made them change together. Splitting on "is it
  a string constant or a struct" is not an axis. `core/workspace` keeps what is
  left, which is one subject: the names and numbers both ends derive.
- **The proxy must be transparent to hijacked and streamed connections — and
  must not over-detect them.** Both directions of this are load-bearing and
  both have been got wrong:
  - Treating a hijack as an ordinary response loses container stdout, and
    `docker run` exits 0 having printed nothing.
  - Treating an ordinary chunked response as a hijack feeds chunk-size lines
    to the stdcopy demultiplexer (`Unrecognized input header: 49`).
  A hijack is 101, or a docker stream content type with no content length and
  no transfer encoding.
- **Half-close the upstream, never close it.** `docker run` without `-i`
  closes its stdin as soon as attach is established; closing the whole stream
  in response tears down the session carrying the container's output. This now
  lives once, in `core/tunnel`, because the two binaries are the two ends of
  one stream and their copies had drifted to OPPOSITE fallbacks. `Splice`
  leaves a stream that cannot half-close alone; `SpliceAndClose` closes it, and
  that difference is deliberate -- a port forward carries no output stream and
  must not leak a blocked reader. A test pins both. On Windows the endpoint
  pipe is MESSAGE mode, the only one where go-winio has CloseWrite; without it
  the CLI skips the half-close and `exec -i` hangs.
- **The transport is handed its auth and decides none of it** (ADR 0021).
  `core-client/tunnelclient` takes an `ssh.Signer` and an `ssh.HostKeyCallback`;
  `client/internal/session` builds both and is the only place that knows
  how a key is enrolled: a file in `authorized_keys.d`, or a token whose
  invite pins the host key (`session.Redeem`). There is no default host key rule, because
  every default is either a prompt nobody is there to answer or an acceptance of
  anybody -- so a nil callback is refused by name rather than mid-handshake.
  The root `core/tunnel` imports NEITHER SSH library: Go links what is imported,
  and that is the whole reason the agent's go.sum did not move for it.
- **Only `/containers/create`, the error message of a start or restart that
  failed to mount a share volume, the port fields of `GET /containers/json`
  and `GET /containers/{id}/json`, and the `filters` query of `POST
  /volumes/prune` are ever decoded** (ADR 0005, amended 2026-10-14, 2026-10-20,
  2026-11-06, the last for `HostConfig.ExtraHosts` under `host-ports`, and
  2026-11-13). Everything else is copied through. Bodies are handled as
  generic JSON, never typed structs, so unknown fields survive. The prune gets a
  `label!` exclusion of managed volumes and then this machine's collector, so
  `docker volume prune -a` cannot delete a running union's cache volume; it is a
  convenience, not a boundary, since a stock docker over ssh bypasses it. The
  error is read bounded at 64 KiB and only when it matches; the two port
  responses at 16 MiB, chunked included (moby sends JSON over about 2 KiB
  without a length), and only for a 200 `application/json`. A response that
  does not match, parse or fit is relayed byte for byte. What they show comes
  from `ports.Rule`, the same one that opens the forwards; never a second copy
  of that rule. The forward manager lists containers around the proxy and must
  keep seeing the daemon's numbers.
- **A rewritten mount keeps every option it arrived with, `ro` above all.**
  The flag stays on the container's mount, where the daemon enforces it. With
  the opt-in `read-only-exports` setting (off by default; off changes nothing)
  it ALSO makes the share read-only (ADR 0058): `ShareVariant.ReadOnly`, read from the
  `Binds` option list or `ReadOnly: true` on a `Mounts` entry, so a read-only
  and a read-write mount of one directory are two shares, and `write=back`
  becomes `write=ephemeral` for it. This machine's NFS server then refuses every
  mutation (`nfsserve.readOnlyFS`), so a container mounting the `rd-` volume by
  name without `ro` is refused too. It is a wrapper and never a
  `billy.WriteCapability` flag, which would make go-nfs refuse SETATTR and strip
  write from ACCESS: the agent's poker needs its time-set to succeed
  (`readOnlyChange.Chtimes` accepts every one and applies none: an identity-only
  rule fails under `read=cached`, where the poker's mtime is stale), or `ro`
  with `watch=` silently stops working. A
  read-write export of the same directory still writes the same files. Both
  paths carry the flag
  because neither interprets what it does not have to: `Binds` keeps the
  trailing option field verbatim, and a `Mounts` entry stays a generic map with
  only `Type` and `Source` touched. `BindOptions` is the one deliberate
  deletion, because the daemon rejects it on a volume mount. Unit tests pin
  both, and `test/integration.sh` section 9b pins the end of it: the container
  is refused AND the directory on this machine is unchanged.
- **Where the agent sees the HOST's cgroup tree, dockerd is started with
  `--cgroup-parent` under the agent's own cgroup** (ADR 0035, 2026-12-14).
  Otherwise its default `/docker` is the node's root, every container runs
  outside the pod and the pod's limits and the scheduler see none of it. A
  private namespace (`0::/`), cgroup v1, a user `--cgroup-parent` and the
  systemd driver are left alone, and a failure warns and starts dockerd as
  before: never refuse to serve over it. Once, from `Dockerd.Run`, so only
  where the agent starts dockerd itself.
- **A host forward dials the port it was registered for and nothing the
  workspace names, and its bind is allowed only on the account's own bridge
  gateway** (ADR 0057). `host-ports` lists local ports containers reach as
  `host.docker.internal`; `remote host-ports add|rm|set|ls` edit the same field
  and a running session applies it live (`Control.SetHostPorts`). The client asks for a reverse forward on the daemon's
  default bridge gateway per port, and `serveHostPort` carries each connection
  to `localhost:<port>`; the channel's destination is never read, or the
  workspace could reach any local port. `reversePolicy.Allow` takes the branch
  BEFORE `runPort` (an ephemeral run would be refused as "not this run's
  port"), skips the reservation map and returns token 0, because alice and bob
  both bind `172.17.0.1:3000` in different namespaces and the kernel's
  `EADDRINUSE` is the arbiter. Never widen the loopback rule for it, and never
  bind `0.0.0.0`: in shared mode that is the workspace's external interface.
  The gateway rides workspace-info (`Lookup`, never `Ensure`), so a daemon not
  yet booted answers empty and the client asks again after its NFS tunnel has
  started it; only a second empty answer means "too old". The create rewrite
  names the gateway ADDRESS, not `host-gateway`, which the daemon resolves from
  `--host-gateway-ip` when that is set.
- **A published port is the CLIENT's number, not the workspace's** (ADR 0008).
  The rewriter empties `HostPort` so the daemon picks, and records what was
  asked for in `PortsLabel`; the ports manager opens that number locally in
  front of whatever came back. The label is the only record, because forwards
  are rebuilt from the daemon's container list on every reconnect, so dropping
  it silently forwards ports nobody asked for. One container port published
  twice is published ONCE with both numbers in front of it: two bindings asking
  for any port are identical, and the daemon allocates one port for them and
  fails to bind it twice, so the container never starts.
- **A datagram keeps its boundary because of the length in front of it**
  (ADR 0038). An SSH channel is a byte STREAM, so a plain copy delivers two
  datagrams as one and the receiver cannot tell; `core/tunnel` frames them and
  treats a truncated one as an error rather than an EOF. The agent refusing the
  channel type IS the version check: a workspace too old to know it rejects the
  channel, the client opens no listener, and nothing else changes. There is one
  path through the ports manager for both protocols -- `Forwarder.Forward` takes
  the network -- so never add a UDP branch there. The number is honoured only on the machine that asked for it:
  an account's machines each forward the whole account's containers (ADR 0029),
  so on any other machine the container keeps the port the daemon published,
  and two machines can both ask for 8080 without contending for one listener. The refusal moves to the client along with the port, since it
  is the only thing that knows what this machine already has open.
- **An account's machines share one compose project namespace, and nothing
  separates them** (ADR 0029, accepted 2026-08-18). Volumes carry the client in
  their NAME so two machines cannot share a bind mount; container names, compose
  project names and networks have no such thing. The same compose file from two
  machines is one project: either each recreates the other's containers, or,
  when the paths match, one silently serves the other's files. The remedy is a
  `COMPOSE_PROJECT_NAME` per machine, which nothing enforces. Do not add a
  second mechanism that assumes containers are per machine without reading that
  record first.
- **A single file needs BOTH halves, and neither works alone** (ADR 0039). The
  export root must be a DIRECTORY or the kernel cannot mount it, so the file is
  exported as a synthesised one holding just it; and a volume mount is a
  DIRECTORY mount unless `VolumeOptions.Subpath` names something inside it. A
  `-v` of a file therefore leaves `Binds` for `Mounts` in the same walk, since a
  bind string has no subpath field and the daemon refuses one target named twice.
  A SOCKET is refused with the reason, not with "not a directory": what crosses
  a file share is the name and not the kernel object behind it, which is equally
  true of a socket inside a shared directory.
- **A docker.sock bind is the container's own daemon, never the parent's**
  (ADR 0049). `/var/run/docker.sock` as a bind source is passed through, even
  when this machine has one.
- **A mount word is `read=X`, `write=Y`, `owner=U[<sep>G]`, `fmask=O`,
  `dmask=O`, `watch=off|partial|coarse` or `prefetch=off|eager|tree`, nothing
  else, and it is consumed, never forwarded** (ADR 0042). The variant also
  includes a read-only bind (`ro`, Docker's word, not consumed) when `read-only-exports` is on (ADR 0058). `owner=`, the masks,
  `watch=` and `prefetch=` are words of the SHARE and not of the mode:
  `workspace.ParseMode` (the session settings) refuses them, `ParseMount` reads
  them, and `IsModeWord` claims the key so a misspelt value is
  refused here instead of reaching the daemon. `-v` cannot carry `1000:2000`
  (docker/cli refuses a fourth colon), so the separator is any one non-digit
  and docs write `owner=1000.2000`. It arrives in a `-v` option list or in
  `--mount consistency=` and describes the mount THIS program makes; the
  daemon REJECTS what it does not know, so it is taken out whether or not the
  bind is rewritten. Docker's own `default`/`consistent`/`cached`/`delegated`
  (`api/types/mount.Consistency`) are aliases for whole modes; any other
  bare word is refused: a word that is neither namespaced nor Docker's is not
  ours. `--mount` is split on
  commas by the CLI, so both axes reach it as one csv-quoted field. `read=cached`
  is `actimeo=60,nocto` and rests on the watcher poking what changed, which
  is why asking for it with watching off is refused. A share is one
  directory per read, write, owner and mask, and nothing is refused between
  mounts: `workspace.ShareIDFor` hashes the path with all of them (a mask only
  when it is not 0, so no earlier id moved), and a mount asking for a
  new combination gets its own export, volume and union beside the others, and
  nothing changes under a running container. Every variant has a new id, the
  default one included; `LegacyShareID` (the path alone) exists only to restore
  a 0.11 record, and a share restored that way keeps that legacy export, which
  no mount derives, so a new mount never lands on it. `watch=` and
  `prefetch=` are effort spent on one share and RISE: the share runs at the
  highest any mount of it asked for (`Watch.Max`, `Prefetch.Max`), raised
  silently under the registry's lock and read through `Share.Words()` because
  the watcher and the cache hold the pointer. Only `watch=off` on a mount that
  needs the watcher is still refused, being a contradiction within one mount.
  A share's attributes come from the session's
  (`defaultAttrs`, which carries `AlwaysExecutable` on Windows) with only the
  uid, gid and masks replaced; building them from `nfsserve.DefaultAttrs` loses
  that silently on Windows. The share record gained `read`, `write`, `owner`,
  `fmask`, `dmask`, `watch` and `prefetch` WITHOUT a version bump: `readBound`
  drops a record whose version differs. A mask not recorded restores as 0,
  never as the session's default. A record with a variant must have the export
  that variant derives, and one without must have the legacy one. Prefetch is recorded and restored into
  the words, and resumed: a restored share is attached to the cache with them,
  which also lets write-back run for it (ADR 0027, ADR 0042, ADR 0045).
- **A union's root has the share's owner, and an agent that cannot do it is
  refused, not trusted** (ADR 0046). The merged root is the upper directory the
  agent creates as root; `owner=` on a `write=back` mount would otherwise
  change every file but the one git compares. The owner rides `OpPrepare`
  (`cache.Request.Owner`), the child chowns the upper in `makeLayers`, and
  `unions.Manager.chownUpper` repeats it once a union answers, because an
  ADOPTED union was made by an earlier agent. The client reads the capability
  from `cache.Hello.Owner` and refuses a non-root owner against a workspace
  without it, before a volume is created: sending the field anyway is ignored
  silently and the container gets a share it cannot use. Root is never sent, so
  an old workspace keeps working for root.
- **Watching is per share, and the watcher starts with the first share that
  needs it** (ADR 0016, amended 2026-10-14). `read=cached` and every union
  resolve to at least `partial`, and an explicit `watch=off` there is refused.
  A watching share restored from the record starts the watcher itself
  (`Registry.Restored`): the mount that restored it registered nothing, and a
  restore that did not tell the watcher serves it unwatched. The notify channel
  opens once some share watches, once per connection, at connect and from
  `syncWatch` on a connection already up; opened only at connect, a mount made
  after it never reaches a container. `fswatch.tree` holds no root for an
  `off` share and resolves nested roots to the deepest, so which mode strips a
  deletion does not depend on registration order. A directory mounted several
  ways is several roots at one path, all deepest: every event goes to each with
  that root's own mode, removing one root keeps a sibling's watches, and `sync`
  applies a raised mode to a root it already holds (ADR 0042). A watcher that
  will not start refuses the mount that needed it and leaves the session open.
- **A share with `write != through` is a UNION, its lower carries the share's
  READ mode, and the agent is its only writer** (ADR 0042, ADR 0044). The live
  export is the lower layer and a local cache is the upper, so a read the
  cache holds is the workspace's own disk and one it does not FALLS THROUGH
  and is correct, which is what lets the cache be filled in the background,
  bounded by a budget, and still never be wrong. `Spec.Read` names the
  lower's mode and `union_test.go` pins the option string; mounted
  `consistent` instead, every file the fill had not reached revalidated every
  second under a mode whose point was not to. Two things about the union are
  measured rather than chosen: the kernel's overlay cannot be used at all
  here, because an overlay whose lower is NFS is readable only from the mount
  namespace that created it (a container gets EOPNOTSUPP, and so does the host
  under `unshare --mount`); and a file written into the cache LAYER rather than
  through the union stays invisible to a container that already missed on it, so
  the obvious way to fill it is a silent bug. `test/union-probe.sh` measures both
  on every pull request and RECORDS them rather than asserting them, so a kernel
  that changed either answer would turn nothing red. Prefetch runs only when `read=cached` AND a
  union exists: in a `direct` corner the upper holds only what the container
  wrote, because a file in the upper is served with no revalidation and the
  user asked for live reads. An `ephemeral` share is never asked for its
  changes and nothing is carried back from it, INCLUDING on release; an edit
  here still invalidates it.
- **Writing through the union is what closes ADR 0014.** The write is a real
  operation in the container's own view, so its inotify fires natively --
  IN_MODIFY, IN_CLOSE_WRITE and IN_DELETE, the last of which nothing here had
  managed. It is also why invalidation rides the watcher BEFORE the mode strips
  anything: a deletion cannot be replayed faithfully over NFS, which is what
  `partial` is about, but it can be applied to a cache exactly, and it is the one
  event the cache must not miss.
- **Write-back is a bind mount's last writer wins, decided by times no tool
  can set** (ADR 0044, amended 2026-10-26). A file the cache holds is decided
  against what the fill SENT, each side against its own baseline. A file it
  never held (every existing file while prefetch is off) is decided by the
  cache layer entry's ctime (`Change.Changed`, of the file, of a whiteout, of
  the earliest opaque MARKER and never the directory's own) less the measured
  skew, against this machine's ctime (`dircache.Cache.ChangeTime`: `Stat_t` on
  Linux and macOS, `GetFileInformationByHandleEx` `ChangeTime` on Windows).
  Never mtimes where a ctime is to be had: `tar`, `cp -p`, rsync and npm set
  them, and a wrong guess there overwrites somebody's later edit. A copy (same
  size and mtime as the file here, either side rounded to the second) is not a
  change, or a `chown -R` entrypoint rewrites the tree. A time that is not known
  NEVER writes or deletes: an older workspace's deletions are kept, a ctime here
  that cannot be read keeps the file, and the container must be later by more
  than half the round trip (the skew, taken at the round trip's midpoint, is
  known no better): in doubt this machine wins. The side that lost is listed in
  `remote status` (`SkipKept`), decided again every round. There is no
  completeness gate and no fill gate any more; do not bring either back to
  "be safe", since a session closing mid-fill then loses the container's work.
  Only the execute bit is compared or carried: the share reports every other
  bit wide (ADR 0046), so comparing the whole mode reads every copy-up as a
  chmod. Every write and delete it makes here goes through one `os.Root` for
  the share: the workspace names the path, and a link in the share must not
  lead it out (`writeback_link_test.go`).
- **A closing session runs write-back to quiescence first** (ADR 0027, ADR
  0044, 2026-10-26). `Session.Close` stops serving, then `settleWriteBack`
  sends the invalidation queue and runs `Cache.Settle` within 60s, reopening a
  connection the idle sweep released, under a lease and the session's own
  context. Rounds are serialised (`Cache.rounds`): the per-connection loop can
  still be ticking. `remote stop` waits 90s for the process for that reason.
- **Write-back never stops for good, and a failure is classified, never
  final** (ADR 0044, 2026-10-21). The deadline is per store call and a pass
  lands at most 2,000 files in chunks of 200, moving the manifest and the record
  per file. `classifyWrite` sorts a failure into space (stop the pass, back off
  5s to 1 min), name (that path alone is given up on and named once until its
  change differs) or other (pending, the rest carry on); the ADR 0044 table has
  the errnos. Never turn a class into a retry loop without a backoff or a skip
  into a silence. The cache channel is reopened when it dies (`ensureCacheChan`;
  a refusal in words does not retire it), and a refused fill batch is taken back
  out of the tree (`Tree.Unstore`) and retried from 1s to 5 min. The agent
  drains an apply's payload whatever the extraction did: otherwise the next
  request is read out of the middle of a tar and every request on the channel,
  for every share, fails with `invalid character`. A file carried back is marked
  with the consumer's own time (`Baseline.Consumer`) and is never deleted on a
  directory's say-so: the agent stops listing what the cache was written over,
  and reading that silence as a deletion once emptied 5,000 files out of a
  container. A
  prune keeps the record of every registered share, since a share is recorded
  before its volume exists.
- **Write-back deletes or overwrites here only what it has checked against the
  ground truth at that moment** (ADR 0044, 2026-10-21). The listing hides what
  the client wrote through the union, so a file the user created or edited in a
  directory the container replaced is silent exactly like one it deleted. A
  deletion such a directory implies is therefore confirmed absent from the
  consumer's MERGED view (`OpPresent`: lstat, never a link); present, an error
  or an agent that cannot answer means keep. The candidates come from every
  change reported, including those set aside. Each path's state from decide is
  compared with a fresh stat right before its remove, link or rename
  (`stillAsSeen`, the guard `writeUnder` takes), because a pass runs for
  minutes. The FILL never sends a path the consumer lists as changed, held or
  not, unless that change is a copy of what this machine has. An invalidation
  leaves out only a path the consumer changed AFTER this machine did, by the
  same change times write-back uses, asked fresh per flush; without a time on
  either side it sends as it always did, since leaving it out strands the
  container on its version. No file starves the
  rest (a failed chunk ends only itself, paths that keep failing rank last with
  `wbRanked`), and the agent removes after a failed write only a file the entry
  created (`O_EXCL`), never via a temporary renamed in.
- **An overlay marker never reaches the user's tree** (ADR 0044, 2026-10-21).
  fuse-overlayfs records a replaced directory as `trusted.overlay.opaque=y`, a
  character device `.wh..opq` AND a regular file `.wh..wh..opq`, and a deletion
  as a device 0:0 (`union-probe.sh` section 13, recorded, not asserted). A name
  starting `.wh.` is the union's own, so in either direction the client drops
  it and says once that it is a leftover safe to delete. The agent reports
  `.wh.<name>` as `<name>` deleted and a replaced directory as one
  `Change.Opaque`; the CLIENT expands a whiteout or an opaque directory into
  deletions of what the fill sent under it and, when the removal has a time,
  of what this machine has under it (walked once per removal), each only if the
  merged view no longer has it (`impliedDeletions`, `OpPresent`) and through
  `decide`, so a path changed here since is kept. A directory goes only while
  empty, deepest first. A directory removed HERE is dropped from the cache as
  one, or the empty skeleton a `chown -R` copied up is reported as a directory
  the container made and comes back here every round; an empty directory the
  record has paths under is never made here for the same reason.
  `Hello.Carry` and `Request.Carry` negotiate all of
  this, and `Hello.Times` and `Request.Times` the times, modes and empty
  directories: the client asks only if the agent announced, so an old agent is
  never sent the field and never sends a link or a directory an old client
  would read as an empty file. Links keep their target verbatim and are made under the share's
  `os.Root` through a temporary and a rename; Windows without privilege (1314)
  skips the link by path, never a copy or a junction.
- **Never rewrite a named volume**, and never delete a volume without both the
  `rd-` prefix *and* the managed label. A user may legitimately name a volume
  `rd-backups`.
- **A volume a rewrite just ensured is in use, whatever the daemon says, for
  30 minutes.** The daemon calls a volume in use only once a container names
  it, which is strictly after the volume is created -- and the collector runs
  in that gap, because the connection it rides on is opened lazily by the very
  request creating the volume. Losing that race is silent: the daemon
  RECREATES a missing named volume as an empty local one, so the container
  starts with an empty directory where the project should be. `rewrite.Guard`
  is the answer: one lock spans registering a share and creating its volume,
  and `volumeFor` records when it ensured the volume (and a union's cache), so
  the collector spares it for `GuardWindow` (ADR 0006, 2026-12-23). The guard
  lives on the Session, not the connection, or a reconnect forgets what it
  just ensured. Never answer it from the share registry: that never shrinks, so
  a long session kept every volume it ever made. A hosting session collects
  every hour as well as on connect.
- **The Docker CLI is the root, and nothing of ours sits beside it.** Ours is
  all under `remote` (ADR 0024). Putting a flag or a command at the top level
  puts it in docker's own namespace, where `--host` and `--user` already exist
  and where pflag skips the duplicate silently while a clashing SHORTHAND
  panics the whole subtree. This is also what deleted the shim: renaming the
  file to `docker` is the installation, and it needs no code.
- **This binary asks `self.go` which file it is and how to run itself again,
  never `os.Executable` or `exec.Command` directly.** Android refuses to
  execute files in app data directories, so Termux runs a program as
  `linker64 <absolute path>` and the process really IS the linker.
  libtermux-exec hides that in libc, which a Go binary never loads. So
  `selfPath` for the path, because `/proc/self/exe` is the linker and the help
  text would have named THAT as the program; and `selfCommand` for a respawn,
  because the file cannot be exec'd at all and `start` could not launch its own
  session. Both failed naming the linker or nothing:
  `expected absolute path: "start"`, then `fork/exec ...: permission denied`.
  No linker path is written down -- `os.Executable` names the loader already
  running us, and hardcoding one would be a guess about a platform nothing
  tests.
- **Android is the one target built WITH cgo, and it has to be.** It has no
  `/etc/resolv.conf`, so Go's own resolver has nothing to read and falls back
  to `127.0.0.1:53`, where nothing answers: every hostname fails. DNS there
  belongs to netd and bionic's `getaddrinfo` is the way to it, so the binary
  links `libc.so` and the NDK's compiler builds it (ADR 0023). This breaks
  silently in the direction of doing nothing: drop the cgo and it still builds,
  still loads, and resolves nothing. `test/elf.sh` asserts the `NEEDED libc.so`
  for that reason, and asserts the opposite for Linux, which must stay static
  for musl.
- **A docker command this program runs itself carries
  `REMOTE_DOCKER_NO_SESSION=1`.** `exec.LookPath("docker")` may find *us*, so
  without it `remote create` writing a context opens an SSH connection, an NFS
  server and a reverse tunnel to write a line of JSON.
- **One scan reads a docker command line, and it knows which root flags take a
  value.** `invokingDocker` and the context rule both have to read argv before
  cobra parses it, and a scan that treats every non-flag word as the subcommand
  reads `docker --context remote ps` as our own namespace and runs the command
  with no session. `scanRootArgs` is the one walk and `rootFlags` the list;
  they were two loops with the same rules, and one of them had it wrong.
- **Binding the endpoint is not a lock.** On Unix a bind used to remove any
  existing socket first, so a second process silently unlinked a *running*
  one's socket and took its place -- the first kept accepting on an inode
  nobody could reach. Clearing a stale socket is only safe once the lock is
  held (ADR 0017). On Windows the pipe bind does exclude, which is why the two
  platforms failed differently and neither failure named the owner.
- **Closing the endpoint listener asks more than once.** go-winio's pipe
  listener signals its accept goroutine over an unbuffered channel and then
  waits to be told it finished, and a client connecting at that moment can have
  the signal consumed by the connect path and reported as ERROR_PIPE_CONNECTED
  or ERROR_NO_DATA -- neither of which it recognises as a close
  (microsoft/go-winio#85, PR #369 unmerged as of 2026-08-11). The signal is
  spent, the listener waits for another, `Close` waits for the listener, and
  `Accept` never returns, so the session hangs behind it. Signalling again lands,
  because the listener is back in a receptive select on both paths. It presented
  as one CI run in many timing out after ten minutes on Windows.
- **A stream holds its gate lease until it closes.** Releasing it when the
  stream opened meant `docker attach`, `exec -it` and `logs -f` pinned nothing,
  and survived an idle release only because their container happened to be
  running. It is also the only reliable way to tell a stream in use from an
  idle keep-alive connection, which the background session's lifetime depends
  on.
- **`Session.Close` must not wait on the caller's context.** The session owns
  its own; a one-shot command's context is never cancelled, and Close
  deadlocked on exactly that.
- **`git` line endings are forced to LF** by `.gitattributes`. A CRLF
  `#!/bin/sh\r` in the image fails as "not found", naming the interpreter
  rather than the carriage return.
- **A volume names the port it was built for, forever, and the workspace is the
  record of what that port was.** Docker volume driver options are immutable, so
  a managed volume that outlives its reverse-tunnel port can never mount again:
  the failure is `connection refused` against a port nothing on screen explains,
  on a container that worked yesterday. `replaceIfStale` repairs it, but only
  from `/containers/create`, and `compose up` on a container that ALREADY EXISTS
  never creates one. So the agent reads the port back off a machine's own
  volumes before choosing one for a machine it has forgotten (ADR 0032), and
  `clientports` is a cache rather than the record. NARROWER than it looks:
  losing the record gives the first machine back the port its uid derives, so a
  single-machine account loses nothing, and only a volume carrying the client
  label can be attributed to a machine at all. The general rule behind it:
  an address only has to be stable between the CONTAINER and the agent, because
  between agent and client there is no address at all, so never write a
  client-chosen address into durable workspace state unless the agent can
  reconstruct it.

- **A message must not name a cause nobody checked.** SSH's `tcpip-forward`
  refusal carries no reason (RFC 4254), so the client named the likeliest one
  and was wrong in the case that produced it: the account's daemon would not
  start, the forward binds inside that daemon's namespace, and the message sent
  somebody hunting a session that did not exist. The connection is still open
  after a refusal, so the workspace is ASKED. Two other messages were guesses in
  the same shape: a 404 hint naming a `--ws-path` flag nothing has, and a port
  handed out when the record could not be read at all.
- **A mount that has gone wrong stays wrong until the last container lets go
  of it.** Docker's local driver REFCOUNTS a mount: a volume already mounted is
  handed to the next container as it stands, stale included. That is the whole
  reason `compose down && compose up` cures a broken mount where restarting the
  session does not -- down drops the count to zero and unmounts, up mounts
  fresh. Anything claiming to repair a mount has to reckon with that or it will
  look like it did nothing.

- **A payload's codec is chosen from what the AGENT announced, never from what
  the client can produce** (ADR 0044). The greeting carries the list; a
  workspace older than compression names none, and a client that picked for
  itself would send it something it refuses. zstd, which cost the agent a direct
  dependency; ADR 0021 carries the count and what moved it.
- **A serving union is ADOPTED, never mounted over** (ADR 0044). After an agent
  restart the child is an orphan whose mount is still serving every container
  bound to it; mounting again on the same path stacks a second fuse-overlayfs
  on the same upper and work directories, which overlayfs does not allow, while
  the containers keep the mount they already had. The supervisor waits for a
  serving mount to go instead -- which is only safe because "alive" means
  MOUNTED: against a stat it would wait forever on the empty directory a dead
  union leaves behind. Reachable only where dockerd outlives the agent, so
  `test/vm.sh` is where it is asserted and a container deployment cannot show
  it: there the agent is pid 1 and takes every dind with it. A restarted agent
  has no record of the union and answers `Reply.Unknown`; the client asks
  `OpMounted` and, if the filesystem still has it, prepares it again (which
  adopts) before giving the share up (`Session.reprepare`). Never reprepare a
  share `OpMounted` does not list: it was released, and preparing it mounts one
  for nobody on every connection.
- **A union that never mounted looks exactly like one that did, and every
  test passes against it.** Everything reaches a share through a PATH: the
  agent writes the cache through the merged path, the container binds it, an
  edit here is written into it and a deletion removes from it. Leave the
  directory there with nothing mounted on it and all of that still works -- the
  cache is a directory, the container reads it, and the only thing missing is
  the lower, so a read that should fall through returns nothing and the
  container's writes land where nobody looks. Two things follow, and neither
  is optional: `union.Alive`
  asks whether the path is a MOUNT (st_dev against its parent, which works from
  outside the namespace too -- `test/union-probe.sh` section 12), and the
  suites assert that a container's share reports fuse-overlayfs rather than the
  daemon's own disk. Readiness is still the mount and never the process, but a
  child that EXITS TWICE before the mount answers ends `Prepare` with its last
  error (the first exit is absorbed by the 2s restart, since a lower mounted
  before the reverse forward is up fails once and then works), and the union is
  discarded: waiting out `readyTimeout` for a missing fuse-overlayfs named no
  cause, and the budget read as the likelier mistake. `test/vm.sh` section 4
  proves only the capability refusal, which stops the client before `Prepare`;
  the child failing after the capability said ready is covered by
  `agent/internal/unions/child_test.go` alone.
- **The union child enters the daemon's NETWORK namespace as well as its pid
  and mount ones.** With a daemon per account the reverse forward carrying the
  NFS export is bound inside that daemon's netns and reaches nowhere else (ADR
  0019), so a lower mounted from the agent's namespace has no server to talk
  to. Not the cause of any failure yet seen -- the suite that found the union
  broken runs the SHARED daemon, where the child enters nothing -- so this is a
  requirement rather than a fix, and saying otherwise would be naming a cause
  nobody checked.
- **A docker volume's option list is not a mount(2) argument.**
  `workspace.NFSVolumeOptions` is written for the local volume driver, which
  splits kernel FLAGS out of that list before it calls mount(2). `noatime` is
  MS_NOATIME and not something the NFS client parses, so handing the list over
  whole makes the NFS parser reject all of it -- reported as EINVAL, printed as
  `invalid argument`, about a list whose every word is individually valid. That
  is what kept the union from ever mounting. `Spec.LowerMount` does the split,
  and the error now prints the two halves so the next one names itself.
- **A mount option is a claim about the WORKSPACE's kernel, and the floor is
  3.10** (RHEL 7, known to be in use). The NFS client refuses the whole option
  string over one word it does not know, and a docker volume's driver options
  are IMMUTABLE, so an option too new is not a slower mount: it is every mount
  on that workspace failing, forever, until somebody removes the volumes by
  hand. `nconnect=8` needs 5.3 and did exactly that; it is back as
  `REMOTE_DOCKER_NFS_NCONNECT`, off unless a person names it, which is the only
  thing that makes an unchecked kernel requirement acceptable. Every option
  `NFSVolumeOptions` emits is in the table in `core/workspace/kernel_test.go`
  with the kernel it needs and where that was read; adding one means adding a
  row, and a row above the floor fails the test. There is no way to ask the NFS
  client what it parses -- it answers EINVAL and names nothing -- so the check
  is the table, and CI cannot stand in for it: every runner is 6.x.
- **Prefetch is a word of the share, resolved against the mode** (ADR 0045,
  amended 2026-10-14): `prefetch=` or the session default, and off wherever the
  mode is not `read=cached` with a union; naming `eager` or `tree` there is
  refused. `Cache.Touch` keeps its atomic-count fast path (`shares.trees`);
  a lock or a map lookup per NFS read is the silent regression.
- **Prefetch is OFF unless `prefetch: eager|tree` says otherwise, and large
  files are never in it** (ADR 0045). Under `tree`, every NFS READ on a share
  with a cache is a miss, reported by `nfsserve`'s observer to
  `dircache.Cache.Touch`; the tree ships the neighbourhood in batches that
  double as evidence grows, capped at `4 x BDP` per read; the walk is the tail
  and YIELDS (nothing within 2s of a miss, 1 MiB batches). `eager` is the
  same sender with the quiet rule off and `Touch` ignored: one sender, not
  two fills. A file over 1 MiB is NFS's with the page cache for re-reads. The
  observer's paths carry a leading slash and `Entry.Path` does not; `Touch`
  strips it, and a mismatch there presents as a tree that never promotes.
- **A batch lands through the merged mount, and the apply is SERIAL and
  COPIES UP**, so landing a file costs more round trips than reading it and a
  cold union is no faster than a plain mount (ADR 0045, 2026-09-04).
- **A file we land is never truncated first, and the agent does not rename it
  into place** (ADR 0044, 2026-10-15). A container may have it open or mapped
  (git maps its index and what it hashes): emptying it is SIGBUS for a
  mapping and a short read for the rest, so the agent overwrites from the
  start and cuts only if the content is shorter, which leaves a refill of
  unchanged content invisible to a reader. A temporary renamed over the
  target would be atomic and is NOT used: fuse-overlayfs forgets that a
  renamed-in file hides one in the lower, so a later `rm` shows the lower's
  file again (`union-probe.sh` 6d, 2026-10-15). A changed file is still torn
  for a reader mid-write, and a mapped file that shrinks still faults.
  Write-back on THIS machine does rename (`.rd-writeback-<random>` under the
  share's `os.Root`, `dircache/writeback.go`): no overlay there, and a failed
  body or refused rename (Windows, file held open) leaves the user's file
  as it was and the change pending for the next round. The fill's walk and
  the watcher ignore that prefix.
- **A fill cannot carry a deletion, so the client records what it sent** (ADR
  0044). A fill overwrites and adds; a file deleted here while nothing was
  running leaves no event for anyone to replay, so it stays in the cache and
  stays visible to every container. The record of what every batch sent
  (fill, prefetch or invalidation, saved BEFORE it is applied) is what makes
  it removable, and only paths from that record are ever dropped -- a path in
  the cache no batch put there is a container's own file. Write-back refuses
  a recorded path this run did not send and this machine no longer has. The
  record also keeps each file's size and time as sent, so after a restart a file
  the container modified is still told from one this machine made. A watcher
  overflow is the same problem inside a session, which is why `Observer` has
  `Lost` and answers it with a reconcile rather than a log line.
- **A cache volume is never in use as far as the daemon is concerned, and the
  collector must ask the WORKSPACE instead** (ADR 0044). A union is bound into
  a container by PATH, so nothing references the volume behind it and
  `VolumesInUse` always calls it unused. Removing it empties the layer under a
  running container's mount: the mount still answers, the container still runs,
  and the files it wrote are gone -- which is uncommitted work vanishing from a
  directory that looks fine. `rewrite.Guard` covers only the shares THIS
  session prepared, so a container left running across a client restart is
  exactly the case it misses. `OpMounted` asks, and cannot-ask means keep.
  The agent answers it from the FILESYSTEM and not from its own record: a union
  outlives the agent that started it, so after an agent restart the mounts are
  serving while the manager knows nothing about them, and a truthful "none
  mounted" then deletes the cache under a running container. The share ids come
  from the mounts and the client digest from the key that authenticated, so the
  names are the asking machine's own.
- **A union outlives the channel that asked for it, and is
  released only when no container is bound to it** (ADR 0044). The cache
  channel rides the connection, which ADR 0015 releases the moment a session
  goes idle; tying the mount to that unmounts a union under a running
  container, which frees nothing and leaves that container with a mount the
  rule above says can never be repaired. The daemon is the only thing that can
  say who holds one, because a union is bound by PATH and not as a volume, so
  nothing else in the workspace relates the two -- and "cannot tell" means
  KEEP. It presented far from its cause: the container started, read its cache
  and wrote into it, and everything afterwards answered `has no cache; prepare
  it first`, with write-back and invalidation both silent. Not bound is not
  enough: a union just prepared is bound by nothing until its container exists,
  and a client replaces a dead channel while the agent is still ending the old
  one. So `Release` also waits for the machine's LAST cache session to end
  (`Manager.Open`) and keeps any union a `Prepare` answered with while it asked
  the daemon.

- **The cache layer does NOT say who wrote what.** An overlay's upper holds
  what was written through the union, and the fill writes through the union
  too, so its own copies sit there beside the container's. The manifest is what
  separates them, on both ends (ADR 0044). Left unfiltered, every write-back
  round asks for the whole tree back and an idle session is told about every
  cached file every five seconds. The client's baseline is the rule and the
  agent's record only keeps replies small, since an agent restart loses it. A
  baseline is the file as the Store READ it into the tar (`Applied.Read`),
  never a stat after it landed, and a copy lands with its time rounded to the
  second, so it is compared as a copy (`copiedTime`). Get either wrong and our
  own copy reads as the container's change: a file deleted here comes back, and
  one rewritten while it was sent is overwritten with the older version.

- **A fileid comes from ONE spelling of a path, and a containment check
  compares CLEANED paths.** go-nfs stats a just-created file by the absolute
  OS path and everything else by the share-relative one, and the share root
  arrives spelled as the bind was written. Either mismatch shows only from
  a Windows client: a CREATE reply whose fileid no later reply repeats (the
  kernel marks the inode stale; GNU tar fails every utime/chown/chmod), or
  a create carrying a mode refused as leaving the share (EIO).
  `fileid_abs_test.go`, `resolve_test.go` and `machine.yml` pin them.
- **A share reports 0666/0777 owned by root or `REMOTE_DOCKER_SHARE_OWNER`,
  and a union's upper is 0777** (ADR 0046). A plain mount is granted by ACCESS whatever the mode; a
  union checks the copied mode locally and refused every uid but root.
  `fmask=` and `dmask=` clear bits after that, so a mask clearing a write bit
  brings the refusal back for every uid but the owner: docs recommend only
  `fmask=0111`.
- **The share ROOT handle must survive this process; nothing below it needs
  to.** MOUNT issues the root handle once and the kernel never mounts again, so
  a root that stops resolving leaves every lookup starting from something dead
  -- which is a client restart breaking every running container with `Stale file
  handle` against a mount that still looks fine. It is derived from the export
  path (ADR 0033); below it, Linux re-looks-up after `ESTALE`, so go-nfs's
  in-memory handles are fine. The handle FORMAT has a constraint of its own that
  nobody has explained, but it fails loudly in CI rather than quietly here, so it
  lives beside the code in `core-client/nfsserve/handles.go` with a test pinning
  it.
- **The share registry never shrinks, and must not learn to.** There is no
  unregister: a share removed leaves every container mounting it with `Stale
  file handle` against a mount that still looks fine, because the root handle
  is derived from the export path and MOUNT issues it once, and nothing on this
  side can tell which exports still have a live kernel mount. `Shares` also
  feeds the idle release and `rewrite.Guard`, where "in use" must not depend on
  who asked. Bounded by design: one entry per distinct path this process has
  exported, tens of bytes each, for the life of the client process. A share's
  attributes are fixed at startup and its filesystem is built once, so nothing
  replaces a stack that go-nfs still resolves handles to.

- **A WebSocket connection carries its own liveness.**
  `sshd.armDeadPeerDetection` works on a `*net.TCPConn`, and a connection
  arriving through a reverse proxy is a WebSocket wrapping one, so none of it
  applies. `wslisten` pings every 20s on the same 60s budget instead. Take that away and
  a client that vanishes keeps its reverse-tunnel port reserved: the symptom is
  not a lost connection but a REFUSED FORWARD on some later reconnect, with
  containers mounting against a port bound to nothing. It also keeps the tunnel
  alive through a proxy's idle timeout.

- **A port reservation ends when the workspace NOTICES the connection end, not
  when it ends.** A client whose network black-holes leaves a socket that is
  dead and looks alive for the ~15 minutes Linux retransmits, and the agent
  probed for nothing, so the reconnect was refused its own reverse forward:
  a session with no export behind it and containers mounting against a corpse.
  `sshd.armDeadPeerDetection` bounds it with keepalives and
  `TCP_USER_TIMEOUT`. Never remove that and rely on the promise in
  `reversePolicy.Allow`, which is what the comment there already says and what
  nothing enforced.

- **A recorded export is a capability the workspace may name, never a path it
  may supply.** The registry is per process and a volume outlives one, so
  `compose up -d` on containers that already exist starts them without creating
  them, registers nothing, and the mount for the volume made last time is
  answered "no such file or directory" against a directory that is right there
  (ADR 0027). The record fixes that, and it is checked again every time it is
  read: the id is RECOMPUTED from the path, the file is bound to this host and
  account and refused wholesale if either differs. The working directory is a
  share like any other: an export it named would mean a different directory in
  the next process, while the volume naming it would not.
  Restore only from a MOUNT or a root handle that missed, since a kernel
  presents either only for an export it mounts; `Lookup` and `Shares` must
  never resurrect, or "in use" depends on who asked. And never feed the record to
  `rewrite.Guard`: a stopped container already pins its volume, so the collector
  was never the hazard, and doing so would keep every recorded volume alive
  until the record expired.

- **A gate hands out a connection only after asking whether it is alive, and a
  dead one is dropped rather than asked whether anything depends on it.**
  Detection existed and went nowhere: the keepalive closed the SSH client and
  told nobody, so `held` still meant "we have one" and every later request got
  the corpse. The sweep then asked that corpse whether it was busy, got an
  error, and "cannot tell means keep" made it unreleasable, so the session
  wedged until `remote restart` -- which also refused, because `IdleFor` asked
  the same dead connection. `alive` must never do I/O: it runs before every
  request, where `busy`'s round trip cannot.

- **The account is the identity and the machine is the client.** One account's
  machines share the daemon, and therefore containers and images, which is the
  point of using one account from both. They do not share files, because those
  are on one machine, so the export, its port and the volumes behind it are per
  CLIENT (ADR 0029). The client is the digest of the key the agent has already
  authenticated: stable per machine, and impossible to claim, which an id the
  client sent would not be. The uid still decides an account's FIRST port, so
  nothing renumbers; `accounts.Ports` allocates the rest and `Allow` asks it
  rather than recomputing `PortForUID`, because recomputing would refuse a port
  the agent had just handed out.
- **For an ephemeral account the client is the RUN, one client process, never
  the SSH connection** (ADR 0050): keyed on the connection, an idle reconnect
  renames the port and volumes under running containers. A one-off command
  presents the background session's run, so `gc` is that client. A run's port
  is allocated by its reverse forward (port 0), never by workspace-info, or every
  `status` keeps a port for ever; the port is also what keeps a run to one
  hosting connection. Its client never releases the connection for idleness
  (`connGate.keep`), or the run's grace would expire it under a live process.
  Until the run is named nothing per client is served,
  because `Ports.For` answers an empty client with the account's base port. A
  new agent's refusal of the run always carries a reason: an empty one reads as
  an older agent and the client silently becomes a machine.
- **The agent removes only what carries an expired run's client id, and
  cannot-tell means keep** (ADR 0050). Volumes need the `rd-` prefix, the
  managed label, the account and the client, and are kept while a container
  names them or `MountedCaches` lists them; containers and compose networks go
  only with `WORKSPACE_EPHEMERAL_CLEANUP_CONTAINERS`, and a network only
  through a container of the run, since networks carry no owner and on a
  shared daemon another account can name a project with the same suffix.
  Anything kept, or any listing that fails, keeps the run and its port for the
  next sweep: a port freed while a volume names it mounts the next run's
  export. In per-account mode a sweep never touches the runs of an account
  that is not enrolled: cleaning calls `Ensure`, which would start the removed
  account's daemon again, and after a plain `user rm` the runs' volumes still
  sit in `-lib`. They wait, with their ports, until a token brings the account
  back; only a successful `--purge` drops them and frees their ports.

- **A port reservation belongs to a session, not to an account.** One listener
  can hold a port, so `Bind` refuses anybody who is not already nobody,
  including a second session of the same account, and `Release` takes the token
  minted when the reservation was taken. Releasing by name meant a second
  machine's FAILED bind deleted the first machine's live reservation, after
  which `AllowDial` reported the port as free and, on a shared daemon (ADR
  0012), any other account could reach an NFS export that authenticates nobody.
  An ordinary action reached it: opening the client on a second machine.

- **The reverse forward is bound where the daemon is, and shells are not
  there.** With a daemon per account the export listens inside that account's
  dind namespace, so no shell reaches it, its own account's included. What keeps
  them out is the namespace and not `ForwardPolicy`: `AllowDial` gates ssh
  channels, and a shell opening a socket asks no policy at all. Binding in the
  agent's namespace as well would put an unauthenticated NFS export in the
  namespace every shell runs in, which is exactly what a shared daemon (ADR
  0012) must do and why that mode rests on its trust assumption.
  `per-user-dind.sh` section 12 asserts the absence, `integration.sh` section
  11e refuses one account the other's reverse port, and the threat model's
  flow 5 is where it is reasoned about.
- **An `*Account` is immutable once it is in `accounts.Store.accounts`; a
  change means a new one, in a new map.** `Lookup` hands the pointer to the SSH
  authenticator, which ranges `Keys` with no synchronisation, so revoking by
  setting `Keys = nil` on a published account is a data race against every
  connection authenticating at that moment. `reconcile` builds the next map and
  swaps it. That is also what lets provisioning run OUTSIDE the write lock,
  which it must: `useradd` per account under the lock `Lookup` reads through
  meant no session could authenticate for the length of a key-directory pass,
  and `Sync` runs on a 60s poll. `syncMu` is then the only thing keeping two
  syncs from handing one uid to two accounts, and it is never held across a
  `useradd` either: `Known`, the redeem and every key write take it, and one
  `useradd` took 170s (PR 268). A new account is provisioned in the
  background, one at a time and once per process, and published when that
  finishes.
- **Never range a map to assign something durable.** Account uids are handed
  out in `accounts.reconcile`, which used to range the `found` map -- so which
  account got which uid, and therefore which reverse-tunnel port, differed
  between runs on a fresh workspace. `Sync` sorts the key files precisely so
  collisions resolve deterministically; passing the result on as a map threw
  that away. It presented as a test failing about one run in eight.
- **The keys watcher polls as well as using inotify, every directory.** A keys
  directory is expected to be on CephFS/NFS, where inotify never fires for
  changes made on another host.
- **Revoking on an unusable key file takes two reads; a missing one takes
  one.** An account is enrolled exactly while its file holds a key, so emptying
  the file is how you revoke somebody and must keep working. But a file being
  saved is empty for a moment, and a single read cannot tell that moment from
  an emptying meant on purpose. It used to revoke on the first read and log
  "its key file is gone" about a file that was right there, which presents as
  access being withdrawn at random rather than as a race. A file that is
  actually absent has no write window and revokes at once. The rule is PER
  DIRECTORY: an unusable file's first read carries forward what that
  directory contributed last time, so a save in one directory never costs the
  keys of another.
- **The operator's keys directories are read, never written, and the agent
  writes exactly one other** (ADR 0052). `WORKSPACE_KEYS_DIR` is a list the
  agent only reads, because it is a read-only Secret or `:ro` bind in every
  deployment; `WORKSPACE_ENROLLED_KEYS_DIR` is the one it writes, and startup
  refuses the two overlapping. An account's files in all of them merge into one
  `Keys`. Write only through `keyfile_write.go`, which locks per file, renames
  into place and deletes a file left with no key; never remove a key from the
  enrolled directory that an operator directory still enrols, because that
  leaves it working while saying it was removed.
- **Revocation disconnects.** A key is checked only at the handshake, so a
  revoked key kept every connection it had, and its reverse-tunnel port with
  it. `Store.Subscribe` runs after every swap and `sshd/revoke.go` closes each
  connection whose account no longer enrols its key; closing releases the
  ports (ADR 0028). The two-read rule still decides WHEN an emptied file
  revokes. A connection records who it is under the registry's lock and asks
  again there, or a sync landing mid-handshake would sweep before there was
  anything to close. It records that only once a key has SIGNED
  (`VerifiedPublicKeyCallback`): the public key handler also answers keys a
  client merely offers, so recording there showed a peer that never logged in
  as connected, and warmed its daemon.
- **A token login has no account, and may only redeem, once** (ADR 0051).
  `+token:<id>` is checked BEFORE the login is folded, and accepts any key for
  a live id, read-only. The connection carries a `redeemer` and never a
  `sessionAccount`, so every path that asks `accountFor` refuses it; `route`
  sends its sessions to `workspace-redeem` and nothing else. The key enrolled is
  the one the connection authenticated with, never a field the client sent.
  Nothing is spent before the name rules pass and the enrolled directory is
  writable, and every refusal of the token is the one `enrol.Refused`, because
  saying unknown, used or expired apart is an oracle. The banner goes to
  `+token:` logins only: its absence is how a client knows the workspace
  predates tokens, and stock ssh must not see it. The client checks the
  invite's host key fingerprint BEFORE `known_hosts`, which records whatever it
  accepts.
- **Who may manage which account is one pure function** (ADR 0053).
  `authorize` in `sshd/enrolpolicy.go` decides every `workspace-enrol`
  operation from facts the operation gathered, and `TestAuthorize` is its whole
  table; never add a permission check beside it. The caller is the account the
  connection authenticated as, never a field in the request, and an admin is a
  name in `WORKSPACE_ADMINS`, which nothing the agent serves writes. Three
  refusals have no `-f`: removing yourself, the last admin who holds a key, and
  an account or key an operator directory enrols. `user rm` revokes, withdraws
  the account's tokens and removes its daemon container, and keeps `-lib`, the
  home, the unix user, the uid and the ports, so a bound token brings it back
  as it was. `--purge` deletes all of those but the uid, which the uidmap keeps
  so a name is never reused; it removes `-lib` only with both labels and the
  home only if it is the `Home` the store recorded, owned by that uid, never a
  path a daemon reported. A request that revokes its own connection (`key rm -f` of the
  connected key) still gets its reply: `serveEnrol` holds the connection
  through the sweep.
- **A key file is parsed line by line.** Several keys per file is the format,
  and reading it as one stream stopped at the first line it could not parse, so
  a typo or a BOM on the top line silently dropped every key under it. A bad
  line costs that line and is counted in the warning.
- **Accounts use `usermod -p '*'`, not a locked (`!`) password.** Some sshd
  builds refuse public-key auth for locked accounts. Kept even though the agent
  authenticates itself, since a deployment may run sshd alongside.
- **The unix account name is not the account name, and the uid is what
  identifies it.** An enrolled `alice` logs in as `alice`; the unix user is
  `rd-alice` (ADR 0025). `Ensure` keys on the uid, because that is what the
  uidmap binds and what the port and the file ownership come from -- so an
  older workspace's `alice` is adopted as it stands, and a uid held by someone
  this workspace did not create is REFUSED rather than adopted. Adopting one
  hands an enrolled key another user's files, which is a failure that succeeds.
  Only `UnixProvisioner` ever sees the prefixed name: the keys filename, the
  login name, the port ownership and `rd-dind-<account>` all use the account
  name, and a test that asks the unix side must ask for `rd-<account>` --
  spelling it `<account>` made `id -nG` fail and the suite read the failure as
  a pass.
- **The WSL backend's decisions live in `wsl.go`, which has no build tag.**
  Only running wsl.exe is Windows-only. Two things there are worth keeping:
  wsl.exe writes UTF-16, so its output read as bytes looks like text with NULs
  between the characters and every `Contains` against it fails silently; and
  `wsl -l -v` marks the default distribution with an asterisk COLUMN, so the
  name of a default distribution is not the first field. Both are tested on a
  machine with no WSL, which is the only way they are tested at all.
- **The Hyper-V service authorises BEFORE reading a byte, takes typed
  operations only, and never acts on a path the caller named** (ADR 0055).
  `brokerServer.serveConn` identifies the caller from the pipe
  (impersonation, never a field in a request), checks SYSTEM, an enabled
  Administrators token or a DIRECT member of `remote-docker-users` read live on
  every connection, and only then decodes a request, with unknown fields
  refused. Every op but `create` and `available` needs the machine recorded
  for the caller's SID in `machines.json`; `create` refuses a taken name
  whoever owns it. A machine's files are `machines\<name>` under ProgramData
  with a validated name, never anything from a request; the directory is born
  with a protected DACL. The pipe's DACL withholds pipe-instance creation from
  users, and the client checks the answering process is the service's before
  sending: a squatted pipe would receive the host key, and the pipe's owner
  proves nothing. A machine created through it has `broker: true` and every
  later operation goes the same way (`config.Machine.BackendKey`). CI runs a
  real named pipe against a stand-in; real Hyper-V behind it is by hand only.
- **A machine-backed workspace is an ordinary workspace with a lifecycle.**
  The `machine` block in the config is the only thing that differs anywhere,
  and two commands read it: `rm`, which has a machine to destroy (ADR 0026),
  and `session.connect`, which has one to locate. Never add a second data path
  beyond those: the export, the port forwarding and the rewriting do not know a
  machine from a host in another country. And `rm` REFUSES when it cannot
  destroy the machine, because the config entry is the only record that one was
  ever built.
- **A machine is located and held, every time, and `core-client` in its config is a
  placeholder.** Both halves were measured on a Windows runner
  (`.github/workflows/machine.yml`, 2026-08-11) and both fail as a refused
  connection that names nothing:
  - Windows could not reach `127.0.0.1:2222` while the machine was running and
    its agent listening, and reached the machine's own `172.24.110.158:2222` at
    once. WSL2 forwards localhost through a relay that did not carry it. The
    address is also given out at boot, so a stored one is wrong from the moment
    the machine restarts -- hence asked at every connection, never saved.
  - A machine with nobody in it shuts down, and neither an open TCP connection
    nor a command that runs and exits is somebody. Poking one every ten seconds
    produced a machine that ran for thirty seconds, stopped, and started again
    on the next poke, so its dockerd never became ready and its agent never
    listened. A hold is one wsl.exe session that STAYS OPEN, and the session
    closes it last, after everything that wanted the machine there.
- **A rootfs is a filesystem, and the image's environment is not in it.**
  `docker export` writes layers; `ENV`, `PATH` and the entrypoint live in the
  image config beside them. A machine imported from one starts with the
  backend's environment and none of the image's, which surfaces a long way from
  the cause: dockerd's entrypoint is not on a `PATH` without `/usr/local/bin`,
  the agent restarts it every two seconds forever and blocks its own listener
  for ninety seconds waiting for a socket that will never appear.
  `DOCKER_TLS_CERTDIR` is carried over as EMPTY rather than unset, and empty
  and unset are still different answers. It no longer decides anything about
  the daemon -- naming `dockerd` skips the block that reads it, see the
  invariant below -- and what still reads it is dind's `docker-entrypoint.sh`,
  which points a client with no `DOCKER_HOST` and no socket at
  `tcp://docker:2376` when it is set.
- **A VM workspace is the same agent, not a mode.** ADR 0025 moves two things
  to the operator -- starting dockerd (`WORKSPACE_ENABLE_DIND=false`) and, in
  shared-daemon mode only, the NFS client -- and changes nothing else. Never
  add an `if onAVM`: both daemon modes already read one switch and a VM obeys
  it unchanged, which is the same argument ADR 0019 makes about daemon targets.
  The asymmetry that is easy to get wrong: with a daemon per account the NFS
  mount happens inside `docker:dind`, which ships a client; in shared mode the
  machine itself mounts.
- **`shadow` must stay in the image.** The agent shells out to `useradd`, which
  handles the locking between passwd, group and gshadow that hand-editing gets
  wrong.
- **Replay must never mutate.** `core-agent/replay` performs syscalls on
  the user's own files, through the export it is notifying about. `O_CREAT`,
  `O_TRUNC` and a non-identity `utimensat` are all forbidden, even where they
  would produce a better event: the file may have been deleted again between
  the client observing a change and the agent replaying it, and the cost of
  being wrong is data appearing in someone's project. The measured
  `IN_CREATE` from `open(O_CREAT)` is deliberately not used for this reason.
- **The replay primitives are measured, not remembered.** `utimensat` with
  `atime=UTIME_OMIT` gives `IN_MODIFY`; with *both* times set it gives
  `IN_ATTRIB`, which most watchers ignore. That asymmetry is the whole reason
  the feature works, and `test/integration.sh` section 11d keeps both rows so
  a kernel change cannot quietly take it away.
- **An account is resolved to its daemon exactly once, through
  `daemons.Targets`.** Never reintroduce `if cfg.Daemons != nil` at a use site.
  There were nine such branches and the invariant they guarded is one that
  fails by *succeeding*: a session sent to the wrong daemon runs, against
  another account's containers, with nothing logged and nothing failing. The
  shared daemon of ADR 0012 is `daemons.Shared`, an implementation, so there is
  no second path that could drift from the first. The empty string is how "no
  redirection" travels -- `netns.Do("")` stays in this namespace, an empty
  `Host` leaves `DOCKER_HOST` unset -- and that is what lets both modes be one
  code path.
- **A per-account dind is separation, not isolation.** Each one runs
  privileged, so a determined account can still break out and reach another's.
  What ADR 0019 buys is that nobody sees anyone else's work by accident. ADR
  0012's revisit trigger is NOT satisfied by it, and anything claiming
  otherwise -- release notes, README, a commit message -- is wrong.
- **A netns helper must never return a thread whose namespace it could not
  restore.** `socket(2)` uses the calling thread's namespace, so the switch and
  the socket call are pinned to one `LockOSThread`ed thread. If the restoring
  `Setns` fails, that thread is parked forever rather than unlocked: an
  unlocked thread rejoins the runtime's pool still in someone else's namespace,
  and the next goroutine scheduled onto it opens sockets there, invisibly.
  Leaking a thread is the cheap and correct answer.
- **A per-account daemon's answers are untrusted input.** It reports its own
  volume mountpoints and the account is root inside it. `path.Join` is not
  containment -- it CLEANS, so `/proc/42/root` joined to `/../../etc/shadow` is
  `/proc/etc/shadow`, outside the root and looking correct. Nor does joining
  stop a LINK: an absolute one in the middle resolves against the agent's root.
  So the daemon's root and the path the daemon reported are kept apart
  (`replay.Locate`, `replay.Mount`), and everything below the root is resolved
  without following a link in any component: `core-agent/nofollow` for the
  poker and the union probes (`union.Alive`, `MountedShares`), an `os.Root` for
  the cache (`unions.openAt`) and for `unions.Capability`, which follows a link
  that stays inside the image and nothing else. With the shared daemon the
  trusted part runs down to where the account's own data starts.
- **`rd-dind-<account>-lib` is the account, and the container in front of it is
  disposable.** The graph volume is named and labelled so the daemon container
  can be removed and recreated without losing anything, and so an operator can
  tell which volumes must never be pruned. Anonymous storage here would make an
  ordinary `docker system prune -a --volumes` on the workspace's own daemon
  destroy every account's work with nothing on screen naming it.
- **"Cannot tell" means busy only for a daemon that is RUNNING.** `reconcile`
  will not rebuild a daemon until nothing is running inside it, and it asks the
  daemon, which a crash-looping one never answers. So a broken daemon counted as
  busy forever under a log line reading "has containers running". `idle` asks
  the PARENT for the container's state first: exited, restarting, created or
  dead cannot be running anything. The old rule stands for a daemon that is up
  and slow to answer, where being wrong costs somebody's containers.
- **The command handed to `dockerd-entrypoint.sh` NAMES `dockerd`, and that
  word is the only thing keeping a daemon off TCP.** The script supplies
  dockerd's own `--host` flags whenever the first argument is absent or starts
  with a dash, and one of them is always `tcp://0.0.0.0:2375`, or
  `tcp://0.0.0.0:2376` with `--tlsverify` when `DOCKER_TLS_CERTDIR` is set. So
  a command of flags alone -- which is what both `WORKSPACE_DOCKERD_ARGS` and
  the per-account plan used to be -- puts an unauthenticated Docker API in the
  account's own network namespace, reachable by every container that account
  runs, and in shared mode in the namespace every shell runs in. Nothing here
  has ever dialled it: every path reaches a daemon through a unix socket named
  by `DOCKER_HOST`. Naming the binary skips that block and keeps the one below
  it, which deletes a stale `docker*.pid`, injects tini and sets up iptables --
  and the word is consumed rather than passed on, since `set -- docker-init --
  "$@"` makes it the program tini runs. It also bought 16.125 seconds of every
  daemon start: dockerd sleeps 1s + 15s after the "DON'T BIND ON ANY IP ADDRESS
  WITHOUT setting --tlsverify" warning so a human reads it (moby
  `cmd/dockerd/daemon.go`, `loadListeners`, read 2026-09-08).
  `per-user-dind.sh` section 14 and `integration.sh` section 6a assert both
  halves, for each daemon mode: what the daemon bound, and what a container in
  its namespace can reach.
- **A failed start is remembered for 5 seconds, and that is not a backoff.**
  `ensure` single-flights, so a burst all waits on one leader -- and when the
  leader failed it stored nothing, so every waiter woke, became the next leader
  and paid the whole ready budget again. N callers against a daemon that will
  not start was N x 180s, serialised, and `docker compose up` is hundreds of
  calls. The memo answers them from the record instead. It must stay SHORT: a
  memo cannot tell a daemon that will never start from one somebody has just
  repaired by hand, and refusing a working daemon is the worse mistake.
  `remote-dockerd daemons reset` does NOT clear it in the serving agent: it
  runs as its own process, so it removes the container but clears only its
  own copy of the memo and of the cached daemon. The serving agent keeps
  answering from its memo for up to 5s and trusts its cached daemon for up to
  2s (`aliveTTL`), then recovers by itself. Accepted rather than adding a
  control path into a root process for five seconds. The budget itself is
  `WORKSPACE_DAEMON_READY_TIMEOUT`,
  because what a cold daemon costs belongs to the deployment: about a second on
  a runner, and the 180s default is for a first start on fuse-overlayfs over
  Ceph.
- **A per-account daemon carries no restart policy** (ADR 0019). It used to,
  which made the parent dockerd a second supervisor with no backoff and nothing
  in our log. `Ensure` starts one when its account connects and that is the
  whole lifecycle. The cost: an account's detached containers come back when
  that account reconnects, not when the workspace restarts.
- **Never `--rm` a per-account daemon**, and never copy `elevate`'s
  `docker rm -f` opener into `daemons`. elevate's child is a singleton whose
  state is worthless; this one holds somebody's containers, images and volumes.
  `Ensure` on a stopped daemon runs `docker start`.
- **A daemon's runtime state must not survive its container, so the exec-root
  gets a tmpfs -- and NEVER while a daemon is serving from it.** A container's
  `/run` is part of its writable layer, so a daemon KILLED rather than stopped
  comes back with the last life's state still there, and the workspace
  container restarting kills every per-account daemon at once. dind's
  entrypoint deletes `docker*.pid`, which `containerd.pid` does not match, and
  a stale one naming a LIVE pid kills the daemon two ways, both seen in run
  `34240150838`: `pidfile.Write` refuses to overwrite it, so dockerd starts
  containerd, kills it and exits (`process with PID 35 is still running`); or
  `pidfile.Read` believes it, so dockerd starts NOTHING and times out 15s later
  waiting for the containerd it never launched. containerd boots in 0.01s, so
  neither is a budget that was too small, and a fix answering only the first
  mode is half a fix. Measured on a runner: 11 failures in 114 restarts without
  it, 0 in 50 clean stops, because a clean shutdown removes the file itself.
  Seen since at least 2026-08-15 (runs `31853452966`, `31852016220`), which is
  a floor: run history does not reach further back. A per-account daemon gets
  the tmpfs as `--tmpfs` (`daemons.ExecRoot`, which carries the two failure
  modes); the shared daemon of ADR 0012 has the same exposure and gets it from
  the agent, in `supervise.prepareExecRoot`, before dockerd starts. The
  refusals there are the load-bearing half, and are the same discipline as a
  serving union: a path already mounted is left alone, and a live containerd or
  docker socket means a daemon is serving, so mounting would take its
  containerd socket, its shim sockets and its runc state away while it kept
  running, which is worse than the bug. Never answer this by DELETING a stale
  `containerd.pid` instead: a SIGKILLed dockerd's containerd is reparented and
  may genuinely still be running, and deleting the file orphans it. A mount
  that cannot be made is a warning and a daemon that starts anyway, never a
  refusal to serve.
- **Adoption keys on the persisted workspace id, never a container id.** An id
  changes on every redeploy, so adopting by it orphans every account's daemon
  on the first `compose up -d` -- still running, unadoptable, holding their
  users' work, while the agent starts a second set under names already taken.
- **`test/probes/watchprobe` reads raw inotify, not fsnotify.** fsnotify's mask omits
  `IN_OPEN` and `IN_CLOSE_WRITE`, so a probe built on it cannot see the
  primitive under test and would report "nothing happened" convincingly.

- **Pruning never touches a named volume, never starts a daemon and never forces
  an image removal** (ADR 0056). A volume cannot be judged unused by the daemon:
  an `rd-*-cache` behind a union is bound by path and always looks so, and
  removing it empties a running container's mount. The one exception is opt in
  (`WORKSPACE_PRUNE_VOLUMES=on`): a volume listed with `dangling=true` AND the
  daemon's `com.docker.volume.anonymous` label, removed by `volume rm` without
  force, never a name `workspace.IsManagedVolume` accepts, after
  `WORKSPACE_PRUNE_AFTER` from the record's first-seen-dangling map, last under
  pressure and never within the floor. Never `docker volume prune`: against an
  older daemon it removes every unused volume. The pruner's container removal
  stays a plain `rm`. A daemon per account is reached with
  `Targets.Lookup`, never `Ensure`. Images go by each tag or digest reference
  without `-f`, so Docker itself refuses one a stopped container uses; the
  parent daemon gets images only, and `WORKSPACE_DIND_IMAGE` is never a
  candidate. An image's age is when a container last used it, from the record
  under `<state>/prune/`; a missing or unreadable record means now. Every suite
  but `test/prune.sh` runs with `WORKSPACE_PRUNE_AFTER=off` and
  `WORKSPACE_PRUNE_ABOVE=off` (`start_workspace` in `test/lib.sh`, `test/vm.sh`,
  `kubernetes.yml`): a runner's disk sits near the threshold and the default
  would remove images mid-suite.

## Retired invariants

These were true of the shell design and are no longer. Do not reintroduce
them:

- sudoers argument pinning, `workspace-mount --force`, and the mount
  propagation workaround — dissolved by per-bind volumes (ADR 0006).
- The ControlMaster split between the two clients — multiplexing is inherent
  to one `ssh.Client` (ADR 0004).
- The duplicated uid→port formula — one function now (ADR 0021).

## State of play

The shell implementation is gone. The image ships one binary; sshd, sudo, the
key watcher and the mount helpers are deleted, and the agent passed the suite
written against sshd, unchanged, before they were removed.

### Proven end to end, in CI, on every push

Against a real dind daemon, a real kernel NFS mount and the real client
binary: the tunnel, the NFS export, bind rewriting including sources outside
the working directory, automatic port forwarding, managed volume creation,
`docker compose` including one service reaching another over its network and
the EMBEDDED compose bringing a stack up on its own (ADR 0009), a
stock `ssh` still getting a shell on a pty as the enrolled account, the
embedded Docker CLI, `gc`, idle disconnect and reconnect, cross-user port
hijack refusal, `elevate`, the replay primitive matrix (which syscall produces
which inotify event), an edit here firing inotify inside a container with
`REMOTE_DOCKER_WATCH=partial`, the background session (detached start, version
mismatch, self-reclaim), `start && docker run` and `stop && start && docker
run` with nothing between the commands, `docker build` through the proxy --
asserted to be BuildKit and not the classic builder wearing its name, with
`COPY`, `ADD` and `.dockerignore` checked through file CONTENT, `docker buildx`
(`version`, `ls`, `build --load` on the docker driver and on a docker-container
builder, `bake`) -- and the
workspace lifecycle with the docker context appearing and disappearing
alongside it.

What the tools show for a published port (ADR 0008, ADR 0005), in
`integration.sh` 10 and 12 and `per-user-dind.sh` 8: `docker port`, `docker ps`
(with enough containers for the daemon to send the list chunked), `docker
inspect` (`NetworkSettings.Ports` and `HostConfig.PortBindings`) and `compose
ps` printing the number asked for on `127.0.0.1`, while the workspace's own
docker, and an account's daemon, still holds another.

The words a mount carries for its share, in `integration.sh` 14b (2026-10-14):
`owner=1000` and `owner=1000.2000` on `-v` and `owner=1000:2000` on `--mount`
reporting those ids, two containers on one directory at once with `owner=1000`
and `owner=2000` each reporting its own and reading the other's file, and the
same on a `write=back` union's root with git as uid 1000 working there.
`watch=partial` and `read=cached` turning the watcher on for their own
directory with the session at `watch` off, `read=cached,watch=off` refused,
`watch=coarse` poking the directory when a file is deleted here, and a client
restart keeping both the owner and the watching of a share a container still
mounts, `read=cached` ones included (the record carries the variant and the
words). A later mount raising the watch of a share an earlier `watch=off` mount
made, with the edit reaching both containers. In 14c, a compose project with
`prefetch=eager` brought `down` and up again without it, not refused; in 14d,
`write=through` and `read=cached,write=back` containers on one directory at
once, nfs in one and fuse-overlayfs in the other, with an edit here, a write in
either and the other seeing it. In 15e, `prefetch=off` beating the
session's `tree`, and a compose `consistency:` carrying `watch=`, `prefetch=`
and `owner=` into an owned union. What this cannot tell is `eager` from
`tree` for a share nobody reads: both fill it at once.

Write-back past trouble, in `integration.sh` 15g and 16b and `machine.yml`
(2026-10-21, PR 342): a directory the container replaced giving `tools/new`
here, `tools/old` gone and no `.wh.` name anywhere, with the cache channel still
in step; links made in the container arriving as links with their targets as
written; a share on a 2 MiB tmpfs taking a 4 MiB file once resized and a later
file after it; 5,000 files from one burst; a modified file and a new one
arriving after `remote restart -f`; and 18 files written 10s apart with no
client command in three minutes. On a Windows runner `good` and a later file
arrive beside a `bad?name` that NTFS refuses, status names it, and a link
arrives as a symlink. `union-probe.sh` section 13 RECORDS what fuse-overlayfs
writes for a replaced directory and a deleted file and asserts nothing: a
change in it should be read.

Keys and enrolment, in `integration.sh` 11f to 11i: a key in the enrolled
directory and one in the operator's authenticating the same account (ADR
0052); deleting a key file ending an open session, and emptying one ending it
only on the second read; a bound token creating its account with the key in
`enrolled_keys.d` and not the operator's directory, the same token refused
once used, and an unbound one refusing a taken name and creating a new one
(ADR 0051); and `/metrics` answering in the 0.0.4 format with `build_info`,
the process metrics, a connection counted per account and the redemptions
timed (ADR 0054).

The shared daemon surviving an unclean restart, in `integration.sh` 20, which
is LAST in that suite because it kills the workspace container: the exec-root
is a tmpfs AND a mount of its own, pid 1 is planted in its `containerd.pid`,
and the daemon must come back after `docker restart -t 0` with the planted pid
gone. Both halves, because a daemon that happened to start would otherwise hide
a missing mount until the next coincidence.

Read-only exports (ADR 0058), green on PR 379 (2026-11-12): in `integration.sh`
9b, with the setting off, the volume of a `:ro` bind mounted by name without
`ro` is writable, which is the default; in 15c2, with it on, the same write is
refused and the directory here is unchanged, a `ro` mount with `watch=partial`
still fires inotify, a `ro,read=cached` mount sees an edit made here within 20s,
and a `ro` mount asking `write=back` is a union with no write-back in `remote
status`. Planting a file in that union's cache layer from the workspace is not
run.

Probes and the volume prune guard, green on PRs 382 and 383 (2026-11-13): in
`kubernetes.yml` the rendered readiness probe passing `--docker-socket=` and the
liveness probe not, `failureThreshold: 10`, and the readiness command answering
`ok (ssh; no local docker socket to check)` in the running pod (ADR 0035); in
`integration.sh` the write-back section running `docker volume prune -a -f`
through the client with a `write=back` container up, an unrelated unused volume
and an unused managed one removed, the running container's `rd-*-cache` volume
kept, and the file the container wrote before the prune still readable (ADR
0005, 2026-11-13). A stock docker over ssh bypasses that guard and nothing tests
it.

Host ports (ADR 0057), green on PR 367 (2026-11-06): in `integration.sh` 10c a
container on the default bridge and one on a user-defined network reading a
server on the runner's loopback through `host.docker.internal`, a port that is
not listed refused, a compose `extra_hosts` entry kept and not duplicated, no
extra host added with the setting off, the forward surviving the idle release
under a running container, `remote host-ports add` and `rm` applied to the
running session, and `remote status` listing the port; in `per-user-dind.sh` 7d
two accounts binding the same port at once and neither reaching the other's; in
`old-workspace.sh` 3b a 0.5.1 workspace named once as unable to serve it while
a bind mount still works; and in `machine.yml` a container in the WSL machine
reading a server on the Windows runner.

A container's exit status reaching the user, in `integration.sh` 6c: `exit 7`
giving the client 7 rather than 1 or 0, the same with stdin attached (`-i`),
42 through the EMBEDDED CLI, which is the only place `exitCode` runs, a
non-zero container putting NOTHING on the terminal, and `docker wait`
reporting 9 for a detached one. The status crosses the hijacked stream, where
over-detecting a hijack exits 0 having printed nothing; the unit tests reach
only as far as the mapping from `cli.StatusError`.

An EXEC's status, in 6d, which is a second hijacked stream and a different
endpoint (`/exec/<id>/start`, `/exec/<id>/json`): 11, 0, 13 with `-i`, and 21
through the embedded CLI. An INTERRUPTED `docker run`, in 6e: 130 where the
container re-raises the signal, its own 77 where it picks one, and 0 where its
pid 1 has no handler, ignores the signal and runs to completion, which stock
docker does too. *(Checked 2026-10-14 against docker/cli v29.8.2; re-read
`getExitCode` and `forceExitAfter3TerminationSignals` in
`cmd/docker/docker.go`.)*

Since the two axes (ADR 0042), the union (ADR 0044) and the prefetch policy
(ADR 0045), on 2026-09-04 (PR 110): a `read=cached` mount reading a file and
still seeing an edit made here despite a 60s attribute cache, in 2s
(`integration.sh` 15c), which is the watcher's SETATTR doing what the mode
rests on; and every union corner end to end, asserted to report
fuse-overlayfs rather than a directory that resembles one, which is the only
assertion a share whose lower never mounted cannot fake. Through each union:
a read the cache does not hold falling through to the live export, an edit
here reaching a running container, a file deleted here disappearing from one,
a container's write arriving on this machine or, for `ephemeral`, never
arriving, including after the container is gone, a file deleted while NO
client was running being gone from the cache on the next fill, and the union
surviving a client restart with a container still bound to it. The three
corners Docker has no word for are `integration.sh` 15e, `per-user-dind.sh`
7c (inside an account's own dind) and `two-clients.sh` 9 (an ephemeral share
on one machine beside a write-back share on another). The bench ran the same
day and failed its criteria: see the invariant on the serial apply.

Since the root became the Docker CLI (ADR 0024): the binary working under the
name `docker` as a symlink AND as a copy with `remote` still reachable through
it, `remote` being findable in the root's help, `--context <ours>` reaching
that workspace rather than the default, and **a docker context we did not
create being left completely alone** -- which is a promise to other software on
the user's machine and the only one of these that fails silently.

`.github/workflows/kubernetes.yml` installs the chart on a kind cluster behind
ingress-nginx on every pull request and takes a session through it: a file
written on the runner, read inside a container in the cluster through a bind
mount, and an enrolment token redeemed through the ingress, whose key lands in
`enrolled_keys.d` with the `authorizedKeys` Secret unchanged. It also runs
`helm lint` and a render of every configuration through `kubeconform`, which
is eight seconds and always worth it. What is NOT covered: any ingress controller
but nginx, and any storage but kind's local-path.

Several replicas (ADR 0035) in the same job, on a kind cluster with two
workers: the RELEASED 0.9.0 chart is installed first, an upgrade is refused
naming `--reset-then-reuse-values` and then the orphan-delete, and after it the
claim UIDs and host key are unchanged and the pod sits under the headless
Service. Scaled to two: the pods on different nodes, four claims on four
volumes, two host keys, each pod's `WORKSPACE_PUBLIC_URL` expanded to its own
name, the headless name, each pod's name and SRV `_ssh._tcp` resolving, six
connections through the ingress with `upstream-hash-by` reaching one replica,
four ephemeral runners against the collective name each listed on exactly one
replica and cleaned up there after scaling down, and a runner naming the second
replica by its own name running there with a working bind mount.

`test/vm.sh` runs the agent ON THE RUNNER with no container
around it (ADR 0025), which is the VM deployment: `WORKSPACE_ENABLE_DIND=false`,
a real unix account provisioned on the runner itself, a session, and a bind
mount resolving through NFS in both daemon modes. The runner is an Ubuntu
machine with docker, so that is exactly what is proven -- not systemd, which
starts nothing here, and not any other distro.

`test/per-user-dind.sh` runs the same workspace with two
enrolled accounts and a daemon each (the default since ADR 0019): that they reach
different daemons, that neither can list or stop the other's containers, that
each account's bind mount resolves (which is the only real proof the reverse
tunnel was bound inside that account's netns), that both publish the same port
at once, that a shell's `DOCKER_HOST` is its own daemon, that neither account
is in the `docker` group, that NO account's shell can reach the NFS export at
all, that an account's daemon binds no Docker API on 2375 or 2376 and a
container in its namespace reaches none, and that restarting the agent adopts
the running daemons with their containers intact. Section 16 is account
management (ADR 0053): a non-admin refused tokens for others and unbound ones
while its own token enrols a machine, `user rm` refused while a container runs
and with `-f` removing `rd-dind-<account>` and keeping `-lib`, the account
redeeming again with its uid and images, an admin unable to remove itself or
the last admin's key, and removing an admin still in `WORKSPACE_ADMINS`
saying so. Section 17 is `user rm --purge -f`: `-lib`, the home, the unix user
and the `clientports` lines gone, the uidmap keeping the name, and a bound token
bringing it back with the same uid and an empty daemon.

`test/nfs-resilience.sh` asks what a mount DOES when the thing behind it goes
away, on both layers and both ways a connection can end: a session released, a
client process restarted, and the ssh port or the tunnel port black-holed with
iptables. It is where the refcount behaviour, the ~180s cost of a blocked
mount, the "connection refused" with no session, and the root-handle fix are
measured. Two rules for editing it are in its header, and both cost a day when
broken: no `cmd | grep -q`, and never observe a mount with a docker command,
because every one of them reopens the connection it was meant to catch broken.

`test/two-clients.sh` runs ONE account from TWO client
machines at the same time (ADR 0029): two state directories with a key each,
the second enrolled by a token the first created, which needs no admin
(ADR 0053). It proves neither is refused its reverse tunnel,
that the workspace recorded a different port for each, that each container reads
ITS OWN machine's file through a bind mount, that both see a container the other
started, and that a collection on one leaves the other's volumes alone and its
mounts working.

`test/ephemeral.sh` runs an ephemeral account (ADR 0050) beside a machine
account, once per daemon mode, with a 20s grace and a limit of four. Four
client processes share one key and each sees its own directory at ONE checkout
path (a mount namespace each). It asserts four client ids and four ports, none
in `clientports`; one share with four `rd-<client>-` volumes; each container
and each concurrent embedded `compose up` (its own `<dir>-<client>` project)
reading its own run's file; a clean end and a `kill -9` each leaving nothing
carrying that client id after the grace while the others keep reading; an
outage shorter than the grace keeping the port and a running mount; an agent
restart cleaning a killed run and reattaching a live one on its old port and
volume; a fifth run refused within 20s naming the limit; cleanup of a run
ended cleanly and of one killed with `-9` each unmounting that run's
`write=ephemeral` union and removing its cache volume while another run's
union keeps serving; and the machine account's port and volumes unchanged
throughout. Its last section runs a workspace with a 180s grace and
black-holes the agent's port until the agent declares the peer dead (~60s),
then asserts the run reattaches from its grace on the same port, with a
container started before the block reading its mount again. `kubernetes.yml`
adds the autoscaled shape: an unprivileged client Deployment under the
`restricted` Pod Security Standard, one key from one Secret, scaled 1, 4, 1,
with `docker info` and a bind mount of the same path reading each pod's own
name, and only the surviving pod's run and volume left after the grace. Both
first ran green on main on 2026-10-06.

`.github/workflows/machine.yml` is the only suite that runs a WINDOWS machine
end to end. A Linux job exports the workspace image as a rootfs; a
windows-latest job imports it with the real client and proves the thing the
whole backend is for: `docker run --rm -v ${PWD}:/w alpine:3 cat /w/marker`
reading, inside a container in a machine created ninety seconds earlier, a file
the runner wrote on the Windows side. That single command covers the session,
the SSH transport, the NFS export, the bind rewriting and the daemon in the
machine. It also proves create is idempotent and that `remote rm` takes the
distribution with it, which is the failure worth catching: a running Linux
system with nothing naming it. It ends with GNU tar setting attributes on the
files it wrote, a non-root uid creating a directory, and the conformance probe
below run against a share backed by NTFS.

`test/old-workspace.sh` is the only suite that does NOT build both ends. It
pulls a PUBLISHED workspace image (`ghcr.io/lhns/remote-docker-workspace:0.5.1`
by default, `WORKSPACE_IMAGE` to change it) and runs the current client against
it. Every other suite has both ends knowing every command the other speaks, so
none of them can see a client asking for a channel the workspace has never heard
of, which is what hung a 0.6.0 client against a 0.5.1 workspace with nothing on
screen. It proves the endpoint comes up at all, that a `write=through` mount
reads this machine's file, that NOTHING is said about the cache channel while
nobody asks for one, and that a `write=back` mount is refused by name with a
remedy rather than hanging or being quietly downgraded. It needs network access
to ghcr.io and nothing else.

`test/fs-conformance.sh` runs `test/probes/fsprobe` inside a container against a
plain bind mount on the runner and against a share, and fails on any difference
not listed with a reason in `test/fs-conformance/deviations-*.txt`. The Linux
leg is a suite in `integration.yml`; the Windows leg is the last step of
`machine.yml`, diffed against the same oracle. The deviations that are
deliberate are tabulated in README under "What differs from a bind mount".

`test/msi.ps1` installs the Windows MSI on a runner: `remote-docker.exe` in
Program Files, the install directory APPENDED to the system PATH and not
prepended, `remote-docker remote --help` running from a shell whose PATH came
from the registry rather than from this process, the `docker.exe` feature
installed by default (ADR 0048, 2026-10-29) and also by `ADDLOCAL`; a
`docker.exe` in System32 or on the system PATH (Docker Desktop's folder added as
REG_EXPAND_SZ) coming first and named in the log; a leftover Docker Desktop file
whose folder is NOT on PATH ignored; a `docker.exe` on the installing user's
PATH leaving it out of a silent all-users install with the reason logged,
refusing an explicit `ADDLOCAL` and installing with `ALLOWDOCKERSHADOW=1`, and
installing in a per-user one; and an uninstall that takes both names and the
PATH entry with it. PATH is a
feature that can be left out, added and removed by Modify, and is kept across
an upgrade from the latest released MSI (9b to 9d). Sections 9e to 9k run as a
STANDARD local user, never elevated (ADR 0048, 2026-10-28): a silent install
with no arguments refused with error 1925, one with `MSIINSTALLPERUSER=1`
going to `%LocalAppData%\Programs` and the user PATH and touching nothing
machine-wide, the `docker.exe` feature beside a System32 file, a leftover
Docker Desktop one and one on that user's own PATH (set in that user's hive),
the Hyper-V refusal,
a per-user install over an all-users one refused, an all-users install over
the installing user's copy warning in the log and that user then removing
their copy with `msiexec /x`, and a per-user upgrade. Section 9l installs with
reduced UI (`/qr`), which runs the InstallUISequence with no dialog: with no
properties a standard user gets a per-user install and the elevated runner an
all-users one (the identity default, 2026-10-29). The Windows Installer
premises behind it are printed from the logs.
Sections 11 to 19
run the optional Hyper-V workspace against a STAND-IN for Hyper-V (the
`rdstandin` build tag, `machine/broker_standin_windows.go`, which logs its
operations under `%ProgramData%\remote-docker-standin`; `msi.yml` asserts no
release binary contains it): the feature refused without Hyper-V, the service
installed as LocalSystem with Authenticated Users able to start and query it
and nothing more, the group, the machine, config entry and docker context in
the installing user's profile, a STANDARD local user refused with the group's
name and then served by the same logon after `net localgroup ... /add`, that
user starting a stopped service, a name create refuses failing the install
with its message in the log and rolling everything back, a name an existing
workspace already has refused with that workspace left as it was, an upgrade
that would add or drop the feature refused, an upgrade that changes none of
the record, the config or the group and logs no destroy or second create while
closing the standard user's background session, which then starts again, an
uninstall that destroys both machines and removes the service, the group,
ProgramData, the config entry and the context, and Modify adding and removing
the feature. It is `msi.yml`, which runs on changes under `installer/windows/`
rather than on every push -- a Windows runner per push answers the same
question every time, which is the argument that keeps `bench.sh` behind a
label. NOT on the release path: see the not-tested list below.

`test/prune.sh` runs a workspace per daemon mode with pruning turned on (ADR
0056): an image used by a stopped container surviving, an unused image tagged
twice and a build's cache going after the age, named volumes (including an
`rd-*-cache`) untouched, a stopped container going only with `WORKSPACE_PRUNE_CONTAINERS` while
a running one stays, the workspace's own image surviving with no account daemon
left, and `WORKSPACE_PRUNE_ABOVE=1%` removing an unused image and warning once.
With `WORKSPACE_PRUNE_VOLUMES=on` (sections 4 to 6): a dangling anonymous volume
going after the age while a named one, an `rd-*-cache`, one still attached to a
stopped container and a 64-hex volume without the anonymous label stay, and in
a daemon per account the parent daemon's volume stays; with the switch off the
same volume survives the age; under `WORKSPACE_PRUNE_ABOVE=1%` a fresh one is
kept until the floor and then goes.

### NOT tested, and do not claim otherwise

Keep this list honest, and name the assertion rather than the area: "the
`docker run` mechanism under `elevate` is tested" was written here while only
its pure planning function was.

- **A per-user MSI install from the dialog, or by another user.** CI installs
  per user silently as a standard local user (9f to 9k) and with reduced UI
  and no properties (9l), which runs the identity default
  (`NOT AdminUser`, with `MSIUSEREALADMINDETECTION`) and its folder. It builds
  the scope dialog (`ScopeDlg`) but no CI clicks it, so the dialog itself, its
  shield and Back navigation are unrun, and the all-users-over-per-user
  warning is in the log only. In an unelevated administrator's shell AdminUser is
  false, so the dialog defaults to "Only for me" there (choose "For all
  users"); a silent install there is per machine and fails with 1925. Another
  user's per-user copy is not detected by an all-users install. The Hyper-V
  refusal keys on `MSIINSTALLPERUSER=1`, which 9h asserts for a fresh install;
  an elevated Modify adding the feature to a product installed per user, where
  that property is not set, has never run, and nothing asserts the folder the
  registered service runs from.
- **The MSI's Hyper-V workspace beyond one hand run.** CI proves the
  installer, service, group, rollback and upgrade around a stand-in. Real
  Hyper-V under the service, the installing user's identity (`[UserSID]` and
  the impersonated action) under over-the-shoulder UAC, and the dialogs were
  run BY HAND, ONCE, on 2026-10-16, on one computer, as a standard user typing
  an administrator's credentials: the install creating the workspace, a reboot,
  an upgrade whose files-in-use dialog closed a running session, Modify adding
  and removing the feature, and the uninstall (ADR 0048, "Run by hand"). Never
  run: any other Windows build or Hyper-V setup, a domain account or a member
  through a nested group, the arm64 MSI. No CI clicks a dialog or runs real
  Hyper-V. Say "run once by hand", never "tested in CI".
- **Pruning on a WSL or Hyper-V machine, and in `machine.yml`.** The machine
  backends start the agent with its defaults, so pruning is on there, and no
  suite runs it: `machine.yml` lasts minutes and its disk is a machine of its
  own far from the threshold, so it sets nothing.
- **Host forwards beyond the integration suites' one path.** Not tested:
  `docker build` `RUN` steps (BuildKit creates those containers, so no extra
  host is added and only the user's own `--add-host` works), UDP, and a workspace daemon started with `--host-gateway-ip`
  (a compose file's own `host-gateway` would then resolve elsewhere; the
  address we inject is unaffected, and that is read from the dockerd
  reference on 2026-11-06, not a run; ADR 0057 has the re-check command).
- **The cgroup nesting beyond one kind cluster.** `kubernetes.yml` asserts a
  container's cgroup sits under the pod's, on one runtime and cgroup v2.
  Not run: crun and cri-o, cgroup v1, a private namespace in a pod, and the
  kubelet's `memory.oom.group` effect under a real limit. The BuildKit step
  is checked from the pod's view only when the poll finds the process.
- **Swarm itself.** `elevate`'s `docker run` mechanism is tested; the Swarm
  wiring -- templated `{{.Task.Name}}` and `{{.Task.Slot}}`, and publishing
  through the routing mesh -- needs a real cluster. CI cannot cover it. The
  stack file leans on one thing the code does prove: the privileged child joins
  the TASK's network namespace, so the mesh delivers where the child listens
  and `mode: host` is not required.
- **Hyper-V beyond one computer, by hand.** Run end to end by hand on one
  computer and nowhere else: the backend directly on 2026-10-05 (versions and
  what was checked are in ADR 0026), through the service and the MSI on
  2026-10-16 (the entry above). GitHub's runners do not offer Hyper-V, so it
  has no automated coverage and cannot get any: `docs/testing-machines.md` is
  its whole verification, and any other Windows build, Flatcar release or
  network setup is unproven. Its decisions are unit tested as far as a string can be:
  the PowerShell it builds, the Ignition document and its KVP chunks, the
  state and address parsing, the key fingerprint. The Windows test job only
  checks that each script parses. Say "tested by hand", never "tested in CI".
  This is still the strongest entry on this list: WSL at least runs on a
  runner.
- **Windows and WSL beyond one runner image.** `machine.yml` takes a session
  end to end on windows-latest against a WSL workspace, which is one Windows
  version, one runner image and one WSL kernel; nobody working on this has WSL
  on their own machine, so no other Windows build or distribution has ever run
  it. Everything else on Windows is unit tests: say "unit tested on Windows",
  never "the Windows client is tested".
- **macOS, entirely.** Cross-compiled on every push, executed never -- no test
  of any kind has run on it. The endpoint code and the fswatch backend are
  where it genuinely diverges, and the kqueue backend (one fd per *file*) is
  the larger risk of the two.
- **Android, beyond what the file says.** `test/elf.sh` asserts on every push
  that the binary is loadable there and links bionic, and nothing runs it: no
  CI job, no integration test, no emulator. Both architectures ship and only
  arm64 has ever been on a device. Say what was actually done, which is that a
  phone reached a workspace over wss and ran a container, by hand, on
  2026-08-14. `android_amd64` has never been executed by anyone.
- **Creating a symlink from an ordinary Windows account.** Windows needs
  `SeCreateSymbolicLinkPrivilege`, which Developer Mode grants and a normal
  account does not hold, so `os.Symlink` fails with ERROR_PRIVILEGE_NOT_HELD
  and a share refuses the request. `machine.yml` runs the probe's `links`
  group from a Windows client and it PASSES, because GitHub runners are
  elevated, and no job anywhere runs the Windows client unelevated: the one
  thing that would catch this is the thing CI cannot see. The unit tests say
  it by skipping (`symlink_test.go`, `nofollow_test.go`, `model_test.go`).
  Nothing tests the refusal, and nothing stands in for it: see
  `core-client/nfsserve/symlink.go` for why a hard link cannot. The same holds
  for write-back carrying a container's links back: `machine.yml` makes one on
  an elevated runner and the unelevated skip (`dircache`
  `TestALinkThisAccountMayNotMakeIsSkippedAndNamed`) is unit tested only.
  *(Checked 2026-09-07 on an unelevated account here: `os.Symlink` returns
  errno 1314. Re-check with a two-line `os.Symlink` under `go run`.)*
- **A share against a file over 4 GiB.** `test/probes/fsprobe` has no step that
  writes one: its largest is a 1-byte pwrite at a 1 GiB offset (`sparse`),
  which is about allocation and not size. Unicode normalisation IS covered, on
  the two clients CI runs: `names/nfc` and `names/nfd` create, list and unlink
  a composed and a decomposed name, and neither is a listed deviation, so
  neither client alters the bytes. macOS is not one of those clients and is
  untested entirely, so nothing here says what an APFS client does.
  *(Checked 2026-09-08: `grep -n 'one("nf' test/probes/fsprobe/groups.go`.)*
- **Installing a release.** The pipeline runs: ten releases through `v0.6.0`,
  each with an archive per target for client and agent, an SBOM beside each and
  the chart. What has never happened is somebody downloading one and running
  it: no archive has been unpacked on a machine that did not build it, so the
  thing unproven is the artifact, not the workflow that makes it.
  *(Checked 2026-09-06 with `gh release view v0.6.0 --json assets`.)*
  The Windows MSI is the exception and only in part: `msi.yml` builds one from
  a stand-in version and installs it on a runner, and its section 9d downloads
  the latest RELEASED amd64 MSI, installs it and upgrades from it, so a
  tag-built MSI has run there, with default features only. The release path
  runs on every tag: `release.yml`'s `installers` job has attached both MSIs to
  every release since `v0.7.0`. *(Checked 2026-11-11 with `gh release view
  v0.16.6 --json assets`.)* `msi.yml` is triggered by changes under
  `installer/windows/`, so a tag publishes without waiting for it.
- **The arm64 MSI is built and never installed.** `msi.yml` builds both
  architectures, so `wix build -arch arm64` failing is not a release-day
  surprise, and installs only the amd64 one: GitHub offers no Windows arm64
  runner. *(Checked 2026-09-08 at
  <https://docs.github.com/en/actions/reference/runners/github-hosted-runners>;
  re-check there, since no command asks.)*
- **The MSI is unsigned, and nothing verifies it.** The repository has no
  code-signing certificate; `GITHUB_TOKEN` is the only secret any workflow uses
  (re-check with `grep -rn 'secrets\.' .github/workflows/`). SmartScreen's
  warning is therefore expected rather than a symptom, and the MSIs are not in
  `checksums.txt` either, because goreleaser writes that before they exist.
- **The `docker.exe` check reads six folders and PATH, not every folder on
  PATH.** Windows Installer's AppSearch cannot enumerate PATH (ADR 0048,
  2026-10-29), so a `docker.exe` in a folder other than System32, SysWOW64,
  Docker Desktop's two and winget's two link folders is not seen: an all-users
  install shadows it without asking. Other users' PATHs are not read either, and
  a PATH entry spelled through an environment variable the folder tail does not
  match is missed. `test/msi.ps1` sections 7 to 9a assert the folders they
  create. In a 64-bit MSI, `[SystemFolder]` is **SysWOW64** and
  `[System64Folder]` is System32, which is the reverse of what the names say:
  searching only the first builds, installs, and misses the directory people
  mean. CI caught it because the runner had a `docker.exe` in each.
- **The shadow dialog is never clicked.** `DockerShadowDlg` (shown when an
  all-users install would put docker.exe in front of one on the user PATH) is
  built by every `msi.yml` run and clicked by none, like `ScopeDlg`; what CI
  runs is the same condition through the silent and `ADDLOCAL` paths. Its
  Remove event, the default button and the Back chain through `HyperVDlg` are
  unrun.
- **A signal arriving anywhere but during an attached `docker run`.** 6e sends
  SIGINT while the client is inside `runContainer`. Nothing tests SIGINT during
  a `build` or a `pull`, or before the container starts; nothing tests SIGTERM
  anywhere, and nothing tests any of this on Windows.
- **Service affinity anywhere but kind's kube-proxy.** Several replicas rely
  on `sessionAffinity: ClientIP`, and CI runs one implementation of it,
  kube-proxy in iptables mode. IPVS and Cilium's kube-proxy replacement are
  documented to honour it and nothing here runs them *(a judgement from their
  docs, 2026-10-07; re-check kind's mode with `kubectl get cm -n kube-system
  kube-proxy -o yaml | grep 'mode:'`)*. Nor does anything test a client idle
  past `service.sessionAffinityTimeout`, or which split four runners get: the
  suite asserts each run is on one replica, not that both replicas are used.
- **systemd.** `deploy/remote-dockerd.service` is not exercised by anything.
  `test/vm.sh` starts the agent directly, because what it tests is the agent as
  a guest rather than systemd's ability to run a binary.
- **The prefetch policy against a real link.** `dircache/sim_test.go` is a
  MODEL: two round trips per file, a batch available after RTT plus transfer.
  The bench ran on 2026-09-04 and the model was wrong about the apply, which
  costs several round trips per file rather than one per batch; every pass
  criterion failed at latency for that reason. The policy itself is
  therefore still unmeasured: the table in ADR 0045 measures the apply, and
  a table that can tell `tree` from `eager` needs the apply fixed first.
  `integration.sh`'s watching client runs `REMOTE_DOCKER_PREFETCH=tree`;
  every other suite runs the default, off.
- **Page-cache warming as the landing zone** (ADR 0045, step 0.5). Written
  down as a probe and not run; it rests on the container's mount sharing a
  superblock with the agent's, which nothing has checked.
- **Compose's short volume syntax carrying our mode words.** compose-go drops
  them (`format/volume.go` ignores unknown options), so the client warns
  (`composewarn.go`, unit tested) and nothing makes it work. The scan reads each
  file's raw YAML and follows neither `include` nor `extends`. The long syntax's
  `consistency:` survives only with `bind: {create_host_path: false}` (a plain
  bind goes to the daemon as a `Binds` string, and the client warns about one
  without it); `integration.sh` 15e asserts that.
- **Write-back at scale, and a deadline that fires mid-pull.** `integration.sh`
  15g lands 5,000 small files from one burst; the per-call deadline, the
  2,000-file pass and the chunking are unit tested with a stand-in store and a
  fake clock, and nothing has carried back a tree of hundreds of thousands of
  files or a link slower than the runner's loopback.
- **A workspace between versions of the cache channel.** A client that sees no
  `Hello.Carry` carries back no link or replaced directory and says so in
  `remote status`; that is unit tested (`writebackstatus_test.go`,
  `cache_carry_test.go`) and no suite runs a workspace that old. The same holds
  for one without `Hello.Times`: it keeps deletions of files the cache never
  held and status says so, unit tested only.
  `old-workspace.sh` runs 0.5.1, which refuses write=back outright.
- **Case collisions and Windows names beyond one runner.** `machine.yml`
  creates `bad?name` from a container and checks `good` and a later file arrive
  and status names it; a collision between `LICENSE` and `license` is unit
  tested only, where the test filesystem treats them as one. Which names NTFS
  refuses on another Windows build is a claim about Windows, not about this
  code.
- **Write-back's conflict resolution, and the measured clock offset.** All six
  rows of the baseline table are unit tested and the skew correction has its own
  test; no integration suite has ever made a file change in both places at once.
  Say "unit tested", never "tested". Since 2026-10-26 the same goes for last
  writer wins on a file the cache never held, beyond `integration.sh` 15h's one
  case (a container write, the client killed, an edit here, a restart): the
  property test in `dircache/writeback_parity_test.go` and the decide table
  are what cover it. An edit here racing a container write inside the 150ms
  invalidation window (ADR 0016, 2026-10-26) is unit tested only: no suite can
  time a host edit into that window.
- **The premises of bind-mount parity, until CI has printed them.** That
  copy-up through fuse-overlayfs keeps an NFS lower's mtime to the nanosecond,
  that `chown -R` copies files up, that a whiteout and an opaque marker keep
  the ctime of the deletion, and whether a file landed through the union has
  the same ctime through the mount as in the layer are RECORDED by
  `test/union-probe.sh` section 14,
  not asserted; the decision rests on them. Read that section's output before
  claiming any of them. The agent's `Change.Changed` is unit tested on Linux
  only (`changes_times_linux_test.go`), and a whiteout device there only where
  the test may `mknod`.
- **The ctime seam beyond Windows and Linux.** `ctime_test.go` reads a change
  time and checks it moves on a write on whatever runs the tests: Windows here,
  Linux in CI. The macOS file (`Stat_t.Ctimespec`) is vetted and never
  executed, like the rest of macOS, and any other platform keeps every file the
  cache never held.
- **A union child that fails after the capability check said ready.** With
  stock dind `unions.Capability` says `no-fuse-overlayfs` and the client refuses
  before `Prepare`, so no suite reaches the path where the child exits (a
  missing binary the check could not see, a refused lower mount).
  `agent/internal/unions/child_test.go` covers it with a stand-in child.
- **A union on any workspace kernel but the runner's 6.x.** Every suite that
  mounts one runs on a GitHub runner. The 4.18 expectation in README rests on
  fuse-overlayfs's own documentation and a backport argument, not on a run; what
  would settle it is a root mount on a stock pre-4.18 kernel.
- **Union adoption anywhere but `test/vm.sh`.** It is asserted only there,
  write-back resuming after the restart included, because it is only reachable
  where dockerd outlives the agent (ADR 0025): in a container the agent is pid 1
  and takes every dind with it. That suite needs
  `fuse-overlayfs` on the runner, which `integration.yml` installs; without it
  the section skips and says so. Shared-daemon mode only, since stock dind has
  no fuse-overlayfs. With a daemon per account, `OpMounted` sees that daemon's
  namespace only once the restarted agent has adopted it (`Lookup`, never
  `Ensure`), so resuming there rests on the connect's warm-up adopting it before
  the first write-back round, which nothing asserts.
- **`remote set`, and listing or removing tokens.** Unit tested only: `remote
  set` against a config file, and `token ls` and `token rm` on both ends
  (`agent/internal/sshd/manage_test.go` over a real SSH connection,
  `agent/cmd/remote-dockerd/token_test.go`). No suite runs any of them.
- **Watching at scale.** The budget, the exclude list and overflow reporting
  are unit tested against a fake backend. Nothing has run a watcher over a
  10,000-directory tree, and the macOS backend (kqueue, one fd per *file*) has
  never been executed at all.
- **Any workspace kernel but the runner's.** Every suite that mounts a share
  mounts it on a GitHub runner, which is 6.x, so the mount options are proven
  against ONE kernel: an option newer than the floor passes CI and fails in the
  field, which is what `nconnect=8` did to a RHEL 7 workspace. What guards it
  is the table in `core/workspace/kernel_test.go`, a claim about the kernel
  rather than about this code, so only reading the kernel source or `man 5 nfs`
  re-checks a row.
- **Whether `nconnect` helps at all.** `REMOTE_DOCKER_NFS_NCONNECT` offers the
  option that broke that RHEL 7 workspace, off by default and with no kernel
  check: a workspace too old refuses every mount, loudly, and unsetting the
  variable is the remedy. No suite and no bench has ever run with it set, so
  nothing here says it is faster. What is unit tested is that the option list is
  byte-identical without it, that 0 and 1 emit nothing and that 16 is the
  kernel's ceiling.

## Conventions

- **A push is not finished until CI has answered.** Watch the run to the end,
  read the failing job rather than guessing at it, and report what happened
  rather than what was submitted. CI is the only place a real daemon, a real
  kernel mount or a real registry says anything, and it has twice now
  contradicted unit tests that passed: address families duplicating a reported
  port, and a daemon allocating one port for two identical bindings and failing
  to bind it twice.
- **A version is cut as a GitHub RELEASE, never a bare tag, and its body is the
  changelog.** The order is: date the `## Unreleased` heading, commit it to main,
  wait for CI, then `gh release create vX.Y.Z --notes-file` with that section
  extracted from `CHANGELOG.md`. The release page is what somebody arrives at,
  and a tag is not a page: `.goreleaser.yaml` attaches the archives and the chart
  to whatever release the tag has, so the release existing with the right body is
  the part a person has to get right.
- **An assertion prints what it saw.** A one-line failure with nothing to act
  on costs a round trip of ten minutes, and `tail -1` on a docker error prints
  "Run 'docker run --help' for more information" while throwing away the reason,
  which is on the first line.
- **A change is not finished until it has had a cleanup pass, and that pass is
  part of the work rather than something to be asked for.** Read the whole diff
  once more and cut: logic that now exists twice, complexity that arrived while
  trying things and stayed, and comments that repeat the code, repeat each
  other, or restate what an ADR already says.
- **A comment is read by somebody with no context, and must still land.** "The
  other mode", "the old behaviour", "as discussed" name nothing to a reader who
  was not there; name the mode, the flag, the file or the record. The test is
  whether a developer seeing this file for the first time can act on it.
- **Comments are written for somebody reading the code, not for whoever
  debugged it, and the reasoning lives in ONE place, an ADR, with a line
  pointing at it from the code.** Keep the finding and the way it fails
  silently; drop the transcript, the re-derivation and what was tried first.
  Several findings here cost real debugging (the hijack rules, the half-close,
  the genproto exclusion, the go-nfs refusal panic, mount propagation) and
  must survive the edit that shortens them.

- **Commit and pull request titles name the change, plainly.** "Add ws/wss
  transport for the SSH tunnel", not "Reach the workspace over a WebSocket".
  A title is an index entry somebody scans in a log of two hundred; the body is
  where the reasoning goes. The same applies to ADR titles, which name the
  decision rather than argue it.
- No `--` interjections, and few em-dashes. A dash almost always carries a
  clause that wanted its own sentence, and reading around one means holding
  the first half open while the second runs underneath it.
- **Examples, tests and docs never use a real person's name, username or home
  path.** Use alice/bob, `/home/alice` and `C:\Users\alice`.
- bash in `test/`. There is no shell left in the image: `image/` is a
  Dockerfile and nothing else.
- **An assertion matches captured output, never `cmd | grep -q`.** `outputs
  <regex> <cmd...>` in `test/lib.sh` is the one way. grep -q exits on the first
  match, the producer's next write gets EPIPE, and Go turns EPIPE on fd 1 or 2
  into a fatal SIGPIPE: `set -o pipefail` then fails the assertion BECAUSE it
  matched, depending only on scheduling. Measured both ways on 2026-08-13: a
  producer still writing when grep exits gives 141 every time, and the real
  `remote ls` gives 0 failures in 5,067 runs under contention, because it
  finishes writing first. So this is a hazard removed, not a bug fixed, and it
  does NOT explain section 17's intermittent failures, which are still
  unexplained. Windows cannot show it at all: no SIGPIPE, the write is ignored.
- CLI output is one line of diagnosis, and where there is a remedy, one
  indented `fix:` line under it. Never a wrapped paragraph: the terminal's
  width is not ours to guess, so the answer is a message short enough not to
  need wrapping. Help text is the exception, since cobra does not reflow it.
- A finding that contradicts an ADR gets the ADR corrected, not ignored.
- **One ADR, one decision, and a cleanup pass is what keeps that true.**
  Everything a decision needed in order to work belongs in its record; two
  things that could be revisited independently belong in two. A later record
  that CHANGES an earlier answer is merged back into it, because two records
  answering one question means the first now states something untrue. A record
  whose decision is entirely dead is DELETED rather than kept as a tombstone:
  git has it, and a reader scanning the index should not have to step over it.
  Merging or deleting is not free -- there are hundreds of `ADR NNNN` citations
  across code and docs, every one pointing at a record that goes away has to be
  rewritten in its own prose, and `docs/adr/README.md` carries a table of
  retired numbers so an old commit message still resolves.
- **An ADR is technical, not an essay.** Bullets over paragraphs, tables and
  code over description, measured numbers over adjectives; the reasoning, not
  the narration of how it was found. Every record carries `Status` and `Date`,
  and one that has accumulated dated amendments carries a `Current answer:`
  bullet, because today's answer must not require reading a changelog to the
  end.
- **A claim about the outside world carries the date it was checked and the one
  command that re-checks it.** Claims about our own code are covered by tests;
  claims about anything else are covered by nothing and expire silently. Two
  did, on the same day: ADR 0009 said embedding Compose would pin docker/cli
  back a major version, which stopped being true when compose v5 shipped, and
  the retired shim record said Windows had no standalone docker CLI, which `winget install
  Docker.DockerCLI` disproves. Both were quoted as current fact in the README,
  in `--help`, and in advice to a user. If the check cannot be a command, say
  the claim is a judgement and name who would re-make it.
