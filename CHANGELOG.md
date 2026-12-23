# Changelog

Kept by hand, and deliberately not a list of commits: the GitHub release notes
carry those, generated from the git history. This file is the curated view —
what changed that a person using this would notice, and what is still not
proven.

Dates are the day a claim was checked, which matters for the ones about other
software.

## 0.16.11 — 2026-12-23

### Fixed

- **A long-running session now collects the share volumes of directories it
  no longer uses.** Before, every volume it had created was kept until the
  client restarted (1,057 on one workspace after nine days of tools binding
  temporary directories). A hosting session also collects hourly now. The
  client must be upgraded to get it.

## 0.16.10 — 2026-12-15

### Fixed

- **On Kubernetes, containers now run inside the pod's cgroup.** With a host
  cgroup namespace (cgroup v2) dockerd's default parent `/docker` was the
  node's root, so every container and build ran outside the pod and
  `resources.limits` limited nothing. The agent now starts dockerd with
  `--cgroup-parent` under its own cgroup, so the limits apply. **Check
  `resources` before upgrading:** a memory limit below what builds use now
  OOM-kills, and where the kubelet sets `memory.oom.group=1` (kind does) that
  kills the whole workspace container, every account's daemon with it.
  `WORKSPACE_DOCKERD_CGROUP_NEST=off` restores the old placement.
- **The chart passes every on/off value through as written.** `prune.volumes`
  turned anything but `true` into off, so a quoted `"on"` or `"1"` left volume
  pruning off without a word. `prune.volumes`, `prune.containers` and
  `ephemeral.cleanupContainers` now render the value given, refuse a word the
  agent would refuse at render time, naming the key, and render a missing key
  as `false` rather than `"<nil>"`, which stopped the agent starting after an
  upgrade with `--reuse-values` from a chart without the key.

## 0.16.9 — 2026-11-13

### New

- **The agent can prune dangling anonymous volumes, opt in.** A container
  removed without `-v`, or a compose project brought `down` without it, leaves
  its anonymous volumes behind, and a CI runner doing that on every job leaks
  them for good. With `WORKSPACE_PRUNE_VOLUMES=on` (chart `prune.volumes`) the
  agent removes volumes no container names that the daemon labelled anonymous,
  once they have dangled for `WORKSPACE_PRUNE_AFTER`, and under disk pressure
  after build cache and images, never within the last hour. Off by default, since
  a deleted volume's data does not come back with a pull. Never a named volume,
  an `rd-*` volume or the workspace's own daemon's volumes, and a daemon that
  does not label its anonymous volumes (before Engine 23) loses none. On a shared
  daemon one account's disk pressure can remove another account's dangling
  volume. See ADR 0056.
- **Every on/off setting of the agent also takes `on` and `off`**, beside
  `true`, `false`, `1` and `0`.

## 0.16.8 — 2026-11-13

### Fixes

- **`docker volume prune -a` no longer deletes the cache volume of a running
  `write=back` container.** The daemon calls it unused because the union is bound
  by path. The client now excludes managed volumes from the prune and then
  removes the unused ones as `remote gc` would, for the same reasons. They are
  not listed under "Deleted Volumes". A stock docker in an ssh shell on the
  workspace, or an older client, is not guarded.
- **The Helm chart's readiness probe no longer asks the workspace's Docker
  daemon.** It checks only that SSH accepts, so a busy daemon (a large prune, an
  I/O stall) no longer takes the workspace off the ingress. Liveness still asks
  the daemon but restarts the pod only after ten failures in a row (about five
  minutes, `probes.livenessFailureThreshold`) instead of three, because a
  restart kills every account's daemon. Applies on `helm upgrade`. A replica
  whose daemon is hung but whose SSH accepts now stays Ready until liveness
  acts. See ADR 0035.

## 0.16.7 — 2026-11-12

### New

- **`read-only-exports`: serve a read-only bind as a read-only export, off by
  default.** `ro` (`-v ...:ro`, or `readonly` on `--mount`) stays on the
  container's mount, which is all it protected. With the setting on
  (`readOnlyExports`, `REMOTE_DOCKER_READONLY_EXPORTS=on`, `remote set <name>
  --read-only-exports on`) this machine's NFS server also refuses every write
  to the share, so anything else on the workspace that reaches the export, such
  as another container mounting the `rd-` volume by name without `ro`, is
  refused too. The watcher's no-op time-set still succeeds, so `watch=` and
  `read=cached` keep working, and `write=back` on a read-only mount becomes
  `write=ephemeral`. It is read when the session starts and applies to mounts
  made afterwards; existing containers keep their volume until recreated
  (`compose down && up`). It is off because the benefit is narrow: it protects
  a directory only against the workspace side, and only while nothing mounts
  that directory read-write, since a read-write export reaches the same files.
  A read-only and a read-write mount of one directory are then two shares,
  where they used to share an export and, under `write=back`, one union, so a
  reader saw a writer's changes at once. Under `write=back` the read-only
  container sees the other's writes only after write-back lands them on this
  machine and its own share is refreshed (seconds), and the directory is cached
  twice. Under `write=through` nothing changes in what is visible. With the
  setting off nothing changes at all. See ADR 0058.

### Fixes

- **The workspace agent resolves a cache's paths inside the account's own
  daemon filesystem.** Every directory it opens, lists or gives an owner for a
  `write=back` or `write=ephemeral` share now goes through a root confined to
  that daemon, and a link that leaves it is refused. With the shared daemon the
  path down to the cache volume is followed as before.
- **The workspace agent no longer follows links when it pokes a path for a
  watcher.** The path is walked one component at a time from the daemon's root
  (with the shared daemon, from the volume's mountpoint), a link in any
  component is refused, and the poke acts on what the walk reached. The events
  a watcher sees are unchanged.
- **The union probes read the daemon's filesystem without following links.**
  Whether a union is mounted, which shares are mounted and whether `/dev/fuse`
  and `fuse-overlayfs` are present are asked of the account's daemon through
  paths that are not followed through links. The capability check still follows
  a link that stays inside the image, such as `/bin` to `usr/bin`.
- **A large file carried back no longer has to fit in the agent's memory.** The
  agent spools what a container wrote to a temporary file and copies each file
  by the size it declared, and a FIFO in a share is skipped instead of
  blocking the cache channel.
- **A malformed port binding from the workspace no longer stops the session.**
  A `null` entry in a container's `PortBindings` panicked the client.

## 0.16.6 — 2026-11-10

### Fixes

- **`docker buildx` works.** It was an unknown command, so GitHub's
  setup-buildx-action, build-push-action and bake-action failed on a runner
  whose `docker` is this client. `buildx version` reports the real version.

## 0.16.5 — 2026-11-06

### New

- **Containers can reach ports on your machine.** List them in `host-ports`
  (`REMOTE_DOCKER_HOST_PORTS=3000,8931`, or `remote set <name> --host-ports
  3000,8931`) and a container created through this client can dial
  `host.docker.internal:3000`, which arrives at `localhost:3000` here, such as
  a local MCP server. Nothing is forwarded unless listed, and every container
  of the account can then reach those ports. `remote host-ports ls`, `add`,
  `rm` and `set` edit the list, and a running session applies it with no
  restart. `remote status` lists them. Needs a workspace at this release; an
  older one is named in a warning. TCP only.
  Not covered: `docker build` `RUN` steps, UDP, and a workspace daemon started
  with `--host-gateway-ip`.
  [ADR 0057](docs/adr/0057-containers-reach-listed-ports-on-the-client.md)

## 0.16.4 — 2026-10-30

### New

- **The Windows installer installs `docker.exe` by default.** To go without
  it, untick it in the feature tree or leave `DockerName` out of `ADDLOCAL`. An
  upgrade keeps what you had, so an install made without it does not gain it.
- **The embedded Docker CLI is 29.9.2, Compose 5.6.1 and buildx 0.38.1.**

### Fixes

- **A leftover `docker.exe` that is not on PATH no longer blocks `docker.exe`.**
  The installer refused when it found Docker Desktop's file in its folder even
  though nothing ran it. It now counts a `docker.exe` only if its folder is on
  PATH.
- **The installer asks instead of failing when it would take over `docker`.**
  That happens only when an install for all users would come before a
  `docker.exe` on your own PATH, such as winget's. A silent install leaves it
  out and says why in the log.

## 0.16.3 — 2026-10-29

### Fixes

- **The Windows installer offered "For all users" to people without
  administrator rights.** It now preselects "Only for me" when it runs without
  them, as intended.
- **The SBOM of a client archive gave the program's own version as v5.6.0.**
  That is the embedded Compose's version. Every SBOM now names the commit the
  program was built from, as a `v0.0.0-<time>-<revision>` version.

## 0.16.2 — 2026-10-28

### New

- **The Windows installer no longer needs administrator rights.** Without
  them it installs for you alone, into your profile and your own PATH, with no
  UAC prompt; a silent install asks for that with `MSIINSTALLPERUSER=1`. As an
  administrator it installs for all users, as before. The Hyper-V workspace
  still needs an install for all users. If you install for all users while you
  have your own copy, yours is left unused; remove it from Settings > Apps.

## 0.16.1 — 2026-10-26

### Fixes

- **`write=back` (Docker's `delegated`) lost changes to files that already
  existed on your machine.** When a container changed, deleted or replaced a
  file or directory that was there before it started, the change silently
  never arrived, and with prefetch off, which is the default, that was nearly
  every file. A change made just before the client stopped was left behind
  too, and so was everything while a prefetch had not finished or ran out of
  room. Now a `write=back` share carries back what the container does, as a
  bind mount would: rewrites, deletions, replaced and new empty directories and
  `chmod +x` all arrive. When a file changed in both places, whichever side
  changed it last wins, and when your version is kept, `remote status` names
  the container's change. Stopping the client first carries back what is still
  on its way, for up to a minute. An entrypoint's `chown -R` changes nothing on
  your machine.
- **An edit on your machine could overwrite a newer write from the
  container** when the two came within a fraction of a second. The later one
  now wins.
- **A file you deleted or edited on your machine could come back** from a
  `write=back` share's cache, as if the container had changed it, when it was
  the copy your machine had sent there. Most likely after the workspace
  restarted, or for a file being rewritten while it was sent.
- Upgrade both the client and the workspace. With only the client upgraded,
  changed files come back, but deletions made in a container are kept, and
  `remote status` says the workspace needs updating.

## 0.16.0 — 2026-10-23

### New

- **Choose the permissions a share reports**, per mount with `fmask=` and
  `dmask=` or for every mount with `REMOTE_DOCKER_SHARE_FMASK` and
  `REMOTE_DOCKER_SHARE_DMASK`. From a Windows host every file looks executable;
  `fmask=0111` makes them plain `0666` files, so git in a container stops
  recording them all as executable.

## 0.15.0 — 2026-10-22

### New

- **The system PATH entry is now an installer feature.** Leave it out to
  install remote-docker without changing PATH.

### Fixes

- **`write=back` no longer stops for good.** A full disk, a dropped connection,
  a restart of the client, or one file your machine will not accept used to end
  it without a word, and what a container had made (a build's `node_modules`,
  say) never reached your disk. Now it waits and tries again, carries on with
  everything else, and `remote status` says why it is waiting, how many changes
  are left and which files it gave up on.
- **A directory a container removes or replaces is now removed or replaced on
  your machine too**, for the files the cache was filled with. Before, the old
  files stayed.
- **Write-back never overwrites or deletes a file you changed while it was
  running.** It says so once and looks again.
- **Links a container makes arrive as links**, as they do on the share itself.
  On Windows an account without Developer Mode cannot create one: the link is
  listed in `remote status` and the files around it still arrive.
- **`write=back` resumes by itself after the workspace agent restarts** under a
  running container (a VM workspace). Before, the container's writes stopped
  reaching your machine until another container used the same directory.
- **A container started right after a reconnect no longer risks an empty
  directory** where a `write=back` mount should be: the end of the old
  connection could take away the cache the new one had just set up for it.
- **Files named `.wh.something` are no longer written into your directory.**
  Existing ones, such as `.wh..wh..opq`, are leftovers and safe to delete; the
  client says so.
- **Two files whose names differ only in case, on a filesystem that ignores
  case** (such as `LICENSE` and `license` on Windows), no longer make one vanish
  or overwrite the other. The second is named in `remote status` and left.

### Upgrading

- Scripted installs that list features with `ADDLOCAL` must add `Path` to keep
  the PATH entry, e.g. `ADDLOCAL=Main,Path,DockerName`.
- **Update the workspace as well as the client** to carry links and replaced
  directories back. Against an older workspace the client carries back plain
  files only, and `remote status` says so.

## 0.14.0 — 2026-10-20

### New

- **`docker ps`, `docker port`, `docker inspect` and `compose ps` show the port
  on your machine.** `-p 8080:80` now reads `127.0.0.1:8080->80/tcp` instead
  of the workspace's own number, such as `0.0.0.0:32790->80/tcp`. It shows
  what you asked for, not whether the port is open this second. A container
  that dials the workspace host as `host.docker.internal:8080` still does not
  reach your port.

### Fixes

- **A tool that reads the mapped port now connects.** Testcontainers with a
  fixed host port, and anything else that asks inspect which port a container
  is on, was told the workspace's number and dialled `localhost:32790`, which
  nothing listens on.

### Upgrading

- **A script that read the workspace's port from `docker ps` or `docker port`
  now gets your local one.** The workspace's daemon still reports its own
  number, for example to `docker port <container>` in an `ssh` shell on the
  workspace.

## 0.13.0 — 2026-10-19

### New

- **The workspace removes images and build cache nobody uses.** Nothing cleaned
  up before, so a workspace's disk only ever filled. Now an image no container
  has used for 7 days is removed, and so is build cache unused that long, in
  the workspace's own daemon and in every account's. When the disk holding
  `/var/lib/docker` is more than 80% full, unused cache and images go oldest
  first until it is below, sparing anything used in the last hour. Volumes are
  never touched, nor is an image a container still uses, even a stopped one.
  `WORKSPACE_PRUNE_AFTER` (`prune.after` in the chart) and
  `WORKSPACE_PRUNE_ABOVE` (`prune.above`) change the limits; `off` turns each
  off. `WORKSPACE_PRUNE_CONTAINERS=true` (`prune.containers`) also removes
  containers stopped that long. Each prune is one log line, and
  `remote_docker_prune_reclaimed_bytes_total` counts the space.
- **`WORKSPACE_EPHEMERAL_GRACE` takes whole days**, such as `1d`.

### Upgrading

- **Pruning is on by default, also for a VM's own docker daemon.** After the
  upgrade every image counts as used just now, so the age rule removes nothing
  for 7 days; the disk rule applies at once if the disk is over 80%. An image
  you need after it was pruned is pulled again. To keep everything, set
  `WORKSPACE_PRUNE_AFTER=off` and `WORKSPACE_PRUNE_ABOVE=off` (in the chart,
  `prune.after: "off"` and `prune.above: "off"`).

## 0.12.0 — 2026-10-18

### New

- **The Windows installer can set up a Hyper-V workspace.** Select the
  "Hyper-V workspace" feature (or pass `ADDLOCAL=Main,HyperV`) and the user who
  ran the installer, standard user or not, can use a Linux machine on this
  computer straight away; an upgrade leaves it alone, and removing the feature
  or uninstalling deletes it.
- **A Hyper-V service lets a standard user have a workspace.** A Windows
  service `remote-docker-machines` (SYSTEM) makes, starts and destroys Hyper-V
  machines over a named pipe for members of the local group
  `remote-docker-users`, checked live so nobody signs out. Each user can touch
  only the machines they created. `remote machine create --backend hyperv`
  uses it once the installer has set it up.
- **Hyper-V workspaces download their Flatcar image themselves.**
  `remote machine create --backend hyperv` fetches a pinned Flatcar disk,
  checks its SHA512 before unpacking it and keeps it for the next machine, so
  the manual download is optional. `--proxy <url>` sends that download and the
  machine's docker daemon through an HTTP proxy, and a rebuild keeps it.
- **Mount a directory differently in each container.** `read=`, `write=` and
  `owner=` now apply per container, so one directory can be a live mount in one
  and a cached union in another at the same time, and changing a mount's words
  no longer needs a restart. `watch=` and `prefetch=` are shared: the directory
  runs at the strongest any of its mounts asked for.

### Fixes

- **A Hyper-V workspace no longer takes over memory and disk.** A new machine
  grows to at most `--memory` megabytes (4096 unless you say otherwise) and
  shuts down with Windows instead of saving its memory to a file the same
  size. A machine created earlier keeps its settings until it is rebuilt.
- **Upgrading on Windows closes a running background session itself.** The
  installer used to report that it could not close remote-docker while a
  session ran.
- **`--backend hyperv` without `--rootfs` no longer builds from the wrong
  file.** It copied the workspace image's tarball in place of a disk, which
  cannot boot.
- **compose now warns about a long-syntax bind that loses its mount options.**
  compose drops `consistency:` from a bind unless the volume also has
  `bind: {create_host_path: false}`, so the mount came up in the default mode
  with nothing said. The warning names the volume and the line to add.
- **A cached mount is no longer refused while your workspace daemon starts.**
  The first connection after the daemon stopped could refuse every
  `write=back` and `delegated` mount with "update the workspace" until the
  session went idle. The client now asks the workspace again before refusing.
- **No more "Bus error" or short reads while the cache fills a file.** `git`
  and other programs reading a file while a `write=back` or `write=ephemeral`
  cache refilled it could crash with "Bus error" or read it short. The cache
  no longer empties a file before rewriting it, so refilling a file with the
  same content is invisible to a program reading it. A file whose content
  really changes can still read torn for an instant, and a program mapping a
  file that shrinks can still fault.
- **A change copied back to your machine replaces the file in one step.** A
  container's change used to be written into your file in place, so a dropped
  connection could leave a source file truncated. The old file stays whole
  until the new one is complete, and a file another program holds open on
  Windows is retried on the next round.

### Upgrading

- **Each container created after the upgrade gets a new volume.** Every mount
  now has an id that includes how it is mounted, so the same directory mounted
  the same way is a different volume from before. Containers that already exist
  keep working, and their old volumes are collected once those containers are
  gone.

## 0.11.0 — 2026-10-14

### New

- **Mount options in compose files.** `owner=`, `watch=` and `prefetch=` join
  `read=` and `write=` as words a mount can carry, so a compose file can set
  everything without configuring each machine. The `REMOTE_DOCKER_*` settings
  become the defaults for mounts that name none. In compose, use the long
  volume syntax with `consistency:` and `bind: {create_host_path: false}`. The
  README's new "Mount options" section has every word and how to write it in
  `-v`, `--mount` and compose.
- **Choose who owns a shared directory.** `owner=1000` (or `1000.2000` for a
  separate gid; `:` works outside `-v`) makes every file report that uid, for
  an image that runs as another user. `REMOTE_DOCKER_SHARE_OWNER` sets it for
  every mount. It also applies to the top of a `write=back` or
  `write=ephemeral` mount, which needs a workspace from this release; an older
  one refuses a non-root owner there and says so.
- **Cached mounts watch themselves.** `read=cached`, `write=back` and
  `write=ephemeral` used to be refused while watching was off. They now turn
  watching on for their own directory.
- **Changed settings reach a running session.** A `REMOTE_DOCKER_*` variable
  set for a command that differs from what the background session started
  with restarts the session if it is idle, and prints a warning naming
  `remote restart` if it is in use. A variable you did not set changes
  nothing. `remote status` lists the settings the session runs with.
- **Compose warns when it drops mount words.** Compose's short volume syntax
  silently strips `read=`, `owner=` and the rest; the warning names the volume
  and the long form that works.
- The README lists every client and workspace environment variable.

### Fixes

- **git in a container no longer refuses a shared directory** as "dubious
  ownership" when it runs as root. Shared files now report root as their
  owner by default.
- **A container whose shared directory cannot be mounted says why**, naming
  the cause and the fix instead of the daemon's `connection refused`.
- **A `write=back` or `write=ephemeral` mount that cannot start fails within
  seconds** with the reason, for example `fuse-overlayfs` missing from the
  daemon's image, instead of after 90 seconds with none. The agent also warns
  when it starts a daemon that cannot serve such a mount.

### Upgrading

- **Shared files report root instead of your account's uid** (10000 and up).
  An image that relied on that number sets `owner=` or
  `REMOTE_DOCKER_SHARE_OWNER`.
- **One directory, one set of words.** Two containers mounting the same
  directory with a different `owner=`, `watch=` or `prefetch=` are refused
  until the first is gone and the session restarted.

## 0.10.0 — 2026-10-07

### New

- **The chart runs several workspaces.** Set `replicas` and each replica is a
  workspace of its own, on its own node by default (`podAntiAffinity`), so
  autoscaled CI runners are no longer bound to one pod.
  - Clients keep using the one Service name; the Service keeps each client
    address on one replica. Behind ingress-nginx, add
    `nginx.ingress.kubernetes.io/upstream-hash-by: "$remote_addr"` to
    `ingress.annotations`, which the install notes remind you of.
  - Every pod also has a name of its own,
    `<fullname>-N.<fullname>-headless.<ns>.svc`, with SRV records listing them.
  - Replicas share only the keys Secret. Tokens, keys enrolled with a token,
    images and the limit on CI runners are per replica.
  - See "Several replicas" in the chart README.
- **Only admins can create tokens, if you want.** Set `WORKSPACE_USER_TOKENS=false`
  (`userTokens: false` in the chart) and `remote token create` is refused for
  everyone but admins, with a line telling the account to ask one. Existing
  tokens can still be listed and withdrawn, keys are unaffected, and the
  operator's `remote-dockerd token create` still works.

### Fixes

- **Write-back no longer follows a link out of your directory.** With
  `write=back`, a container could make the client create or delete a file
  outside the shared directory through a symlink or a Windows junction in it.
  Now a link that stays inside the directory still works. A file the container
  writes under a Windows junction or an absolute symlink is no longer copied
  back to your machine.
- **An account can hold at most 10 unused tokens it made.** Admins and the
  workspace operator have no limit.

### Upgrading

- **Upgrading the chart from 0.9.0 or earlier needs one extra command.** The
  chart refuses the upgrade and names it:

  ```bash
  kubectl delete sts <release>-remote-docker-workspace -n <ns> --cascade=orphan
  helm upgrade <release> <chart> -n <ns> --reset-then-reuse-values
  ```

  The pod, its volumes, the host key and every enrolled key are kept. Use
  `--reset-then-reuse-values` rather than `--reuse-values` for this upgrade.

## 0.9.0 — 2026-10-06

### New

- **Join a workspace with a one-time token.** Whoever runs the workspace runs
  `remote-dockerd token create --account alice` and hands you the line it
  prints. Running it, `docker remote create <name> --token rdt1.…`, adds the
  workspace and enrols your key, with no key file to copy anywhere. A token
  works once, expires after a day, and tells your machine which host key to
  expect, so even the first connection is checked. On Kubernetes, tokens point
  at the chart's `publicURL`, by default the ingress.
- **Manage accounts from your own machine.**
  - `remote token create` enrols another of your machines.
  - `remote key ls|add|rm` lists and changes your keys.
  - Accounts named in `WORKSPACE_ADMINS` (the chart's `admins`) can also create
    tokens for anybody, list everyone with `remote user ls`, and remove an
    account with `remote user rm bob`.
  - Removing an account cuts its access and stops its daemon, but keeps its
    images, volumes and files, so a new token brings it back as it was.
    `--purge` deletes all of it, and cannot be undone.
  - A removed name is never given to anybody else.
- **`remote set` changes a workspace's settings**, for example
  `remote set dev --user bob`, keeping everything else.
- **Keys can come from several directories.** `WORKSPACE_KEYS_DIR` takes a
  comma-separated list, which the workspace only reads. Keys enrolled with a
  token go into `WORKSPACE_ENROLLED_KEYS_DIR` (by default
  `<state>/enrolled_keys.d`). An account's keys from all of them are merged.
- **Autoscaled CI runners can share one key.** Before, the second runner using
  a key was refused, or two jobs shared a volume.
  - List the account in `WORKSPACE_EPHEMERAL_ACCOUNTS` (the chart's
    `ephemeral.accounts`), and each runner gets its own tunnel and volumes.
  - They are removed two minutes after the runner goes away, and up to 8
    runners can run at once by default.
  - Images and the build cache stay shared.
  - The built-in `docker compose` gives each runner its own project; a separate
    `docker compose` needs `COMPOSE_PROJECT_NAME` set per job.
  - See "CI with autoscaled runners" in the README.
- **Prometheus metrics.** Set `WORKSPACE_METRICS_ADDR=:9090`, or
  `metrics.enabled` in the chart, to serve `/metrics` on its own port. It
  covers:
  - connections;
  - CI runners and their cleanup;
  - token use and account daemons, with timings;
  - the running version and the usual process figures.

  It is off by default. The port has no password, so keep it reachable only by
  your Prometheus: see "Metrics" in the README.

### Fixes

- **A file you deleted no longer comes back from a `write=back` cache.** If
  you deleted a file while no session was running, the next session could, in
  rare timing, copy the cached copy back into your directory.
- **Revoking a user's key now ends their open sessions.** Deleting or
  emptying their key file used to stop only new connections, and anything
  already connected kept working.
- **`remote create` no longer turns a machine workspace into a plain one.**
  Doing so left `remote rm` unable to remove the machine.
- **`remote create` refuses an address or user that cannot work.** Before, it
  saved them and the next command failed. An `https://` address now suggests
  `wss://`.
- **Hyper-V machines work.** `machine create --backend hyperv` failed every
  time, and a machine booted without its configuration. The machine's private
  host key no longer stays in the VM's settings after first boot, and
  `machine create` no longer warns that the backend is unproven.
- **`machine rebuild` and `machine create` keep a machine's backend.** Without
  `--backend` they treated a Hyper-V machine as a WSL one. Naming a different
  backend is now refused.
- **A rebuilt machine works straight away.** Commands no longer fail with
  `host key ... has CHANGED` after `machine rebuild`, or after `remote rm` and
  `machine create`.
- **`machine create` without `--rootfs` can be run again** instead of
  reporting "built from different settings".
- **`machine status` checks the agent**, reports `not answering` and exits 1
  when it is down, and suggests `machine stop` then `machine start`, which
  keeps the machine's images.
- **`machine create` suggests a command that reaches the new machine.**
- **`remote rm` works on a Hyper-V machine whose VM was already deleted.**
- **`--context` works**, as do `--config`, `-H`, `-D`, `--log-level` and the
  TLS flags. Before, only `DOCKER_CONTEXT` was honoured.
- **`remote ls` lines up its columns.**
- **A client with no usable home directory can serve a session.** With
  `REMOTE_DOCKER_ENDPOINT` set, a client running as a user with no home, such
  as a container started under an arbitrary user id, failed with
  `mkdir /.local: permission denied`. It now needs only the endpoint's own
  directory. Linux and macOS.
- **Two containers starting at once on one `write=back` or `write=ephemeral`
  directory no longer race.**
- **A cache is kept when the workspace cannot tell whether it is in use.** A
  `write=back` or `write=ephemeral` directory's cache could be deleted under a
  running container when the workspace failed to list its mounted caches.

### Upgrading

- A workspace whose `WORKSPACE_KEYS_DIR` contains `<state>/enrolled_keys.d`
  refuses to start until `WORKSPACE_ENROLLED_KEYS_DIR` names a directory
  outside it.
- A machine created without `--rootfs` by 0.8.1 or earlier still needs one
  `machine rebuild` before `machine create` accepts it again. The rebuild
  discards the images and containers inside it.
- A machine built by 0.8.1 or earlier keeps the old host key check until it is
  rebuilt.

## 0.8.1 — 2026-09-30

### Fixes

- **Piping input into a container on Windows no longer hangs.**
  `echo hi | docker exec -i c cat` printed `hi` and then waited forever, and so
  did a piped `docker run -i`: the container never learned that the input had
  ended.
- **Containers can use the Docker socket.**
  `-v /var/run/docker.sock:/var/run/docker.sock` failed with "cannot export".
  The container now gets the Docker daemon it runs on, as with a local Docker
  ([ADR 0049](docs/adr/0049-a-docker-sock-bind-names-the-containers-daemon.md)).
- **A username with capital letters works.** A user set as `Alice` was refused
  with "no such account", because the workspace names accounts in lowercase.
  The name is lowercased before connecting now, a plain `ssh Alice@...`
  included. A name no account name can be made from is an error that says so.
- **Mounting a workspace path from Git Bash works.** Git Bash turns any
  argument starting with `/` into a Windows path before remote-docker sees it.
  For a path that exists on the workspace rather than on your machine, such as
  `-v /lib/modules:/lib/modules:ro`, the mount failed. remote-docker now undoes
  that conversion.

## 0.8.0 — 2026-09-25

### Security fixes

- On a shared daemon, one account could reach another account's file server by
  dialling its tunnel port as `localhost` or `::1` rather than `127.0.0.1`.
  Every loopback name is one reservation now.
- Any connection could cancel another account's reverse forward, the tunnel
  carrying its files, and the victim could not bind that port again until it
  reconnected. A cancel reaches only the connection's own forwards now.
- A symlink a container left in its union could steer the agent, which runs as
  root, out of the share: a fill could write files on the workspace itself, and
  a drop or a pull could delete or read them. Every cache path is resolved
  inside the share now.
- A crafted NFS client could chmod whatever a symlink in a share names,
  including a file outside it. A mode change on a symlink is refused, as Linux
  refuses one.
- Two machines of one account binding the same path were handed one union, so
  one machine's container read the other machine's files and its fill wrote
  into them. Unions are per machine now.
- Replacing a leaked key in an account's key file did nothing while
  provisioning that account kept failing: the old key still authenticated and
  the new one did not.

### A file deleted here stays deleted

A file deleted on this machine could come back from a union's cache. What a
fill sent was recorded only when a prefetch finished, so a file sent by
invalidation, by a share without prefetch or by a prefetch that was cut off
stayed in the cache, and write-back could carry it back. Every batch is
recorded now, and a file deleted while nothing ran is taken out of the cache on
the next fill.

A file deleted here while a container changed it crashed the client. The
container's version is kept now.

### The working directory is an ordinary share

The working directory was exported as `/cwd`, which meant whichever directory
the client started in, so after a client restart from another directory a
container created from the first project mounted the second. It is a share like
any other now, named from its path.

A client restart also no longer strands a running container's mount of any
directory: the share is restored from the handle the container's kernel already
holds, where it used to answer `Stale file handle`.

### Workspace commands

- **`remote stop`, `rm`, `machine stop`, `machine rebuild` and the agent's
  `daemons reset` refuse while their target is in use**, as `restart` already
  did and as `docker rm` does. `-f` goes ahead.
- The machine commands take an optional name, falling back to `--workspace` and
  then the default, and so do `start`, `stop`, `restart`, `status`, `gc` and
  `enroll`.
- `remote rm` stops the workspace's session before removing anything.
- An unknown workspace name, `--workspace nope` included, and a missing
  workspace are answered in one line with a `fix:` line, by every command.
- `stop` prints `stopped:` or `not running:`, as `start` and `restart` do.
- `daemons reset <account>` with no daemon says `no daemon for <account>`
  rather than claiming to have removed one, and `daemons <typo>` exits 1.

### Leaks, hangs and smaller fixes

- A workspace that accepted the connection and never spoke SSH, such as a
  wedged agent or a proxy forwarding nothing, left connecting waiting forever.
  The handshake gives up after 30 seconds.
- One cache request the workspace never answered held the cache channel, and
  every request queued behind it ignored its own deadline.
- A daemon that stopped answering while the connection stayed up stalled idle
  release for good. The question gives up after ten seconds now.
- An agent whose SSH port was taken hung instead of exiting, so its container
  was never restarted.
- The workspace's dockerd is asked to stop when the agent shuts down, and killed
  only after 20 seconds. It used to be killed outright.
- A change to a FIFO in a share wedged every replayed change after it for the
  rest of the session.
- Ctrl-C on a docker command waiting for a cold daemon made every caller for
  the next five seconds fail with `context canceled`.
- An ordinary WebSocket disconnect was logged as a peer that stopped answering.
- `-p 53:53/tcp -p 53:53/udp` forwarded tcp and silently skipped udp.
- `read=` and `write=` on a named volume, or on a mount of the workspace's own,
  reached the daemon, which refused them. They are taken out of every mount.
- A union mode on a single-file mount built a mount the daemon refuses. It is
  refused up front, with the fix to mount the directory instead.
- Joined and clustered shorthands such as `docker -cci ps` and
  `-Htcp://host:2375` were misread, starting a session for the wrong workspace
  or for a command aimed elsewhere. They are read as docker reads them.
- `host: ssh://dev.example:2299` was always refused as contradicting a `port`
  nobody wrote.
- Adding a workspace beside keyed ones wiped the shared settings at the top of
  the config, such as `host`, from every entry.
- One failed read of the workspace's port record could overwrite it, so every
  other machine's volumes named a port nothing listens on again. A machine
  whose volumes the daemon could not list also had its port guessed; that is
  refused now.
- The collector could remove a `write=back` share's cache volume while a
  container using it was being created.
- A failed prefetch batch left `remote status` reading "filling" for the rest
  of the session. It reads stopped, with the error.
- A kernel watch queue overflow was only logged, so a deletion lost to it stayed
  in a cache. It triggers a reconcile now.
- Two saves of the share record at once, as `docker compose up` makes, could
  leave the older one on disk, and the next client then answered `no such file
  or directory` for a mount it should have restored.
- After the first idle release and reconnect, every mount made earlier wrote
  without the descriptor cache for the rest of the process, which on Windows
  can cost seconds per write.
- A proxy error containing a control character was JSON the Docker CLI could
  not parse.

### Upgrading

- **A script that stops a busy session needs `-f`** now, per the commands under
  Workspace commands. `restart --force` is now also `-f`.
- `remote status` exits 1 when its verdict is not ready, and `machine status`
  when the machine is not running. The output is unchanged.
- **A container created from an `rd-<client>-cwd` volume mounts nothing** until
  it is recreated once, as for any stale volume. `remote gc` then removes the
  old volume.
- A union an older agent left serving is waited out rather than mounted over,
  so on a VM workspace a `write=back` or `write=ephemeral` mount of that
  directory is refused until the containers holding the old union are gone.

## 0.7.0 — 2026-09-08

### Security: no daemon binds an unauthenticated Docker API

Every dockerd here also listened on `tcp://0.0.0.0:2375` with no
authentication: full control of that daemon for anything that could reach the
namespace it sat in. With a daemon per account that is every container the
account runs with `--network host`; with the shared daemon it is every
account's shell. Nothing here ever dialled it. It came from dind's entrypoint,
which supplies dockerd's `--host` flags when the command starts with one, and
the daemon command now names `dockerd` so that block never runs.

The port is gone rather than locked, and with it the sixteen seconds dockerd
sleeps to make somebody read the warning about it. A per-account daemon that
used to take about 17 seconds to answer now takes about 1.

### A daemon no longer fails to start after an unclean restart

Runtime state from a daemon's previous life survived a restart that killed it
rather than stopping it, and dockerd will not start over a stale
`containerd.pid`. For a per-account daemon that was about one start in eighty:
the account's shell waited three minutes for a daemon that was never coming,
with nothing on screen saying why. The workspace's own daemon had the same
defect one level up, reachable only after an unclean end and a restart reusing
the same writable layer.

Both exec-roots are a tmpfs now, as they are on any real machine, so nothing in
them survives. An agent that cannot mount one says so and starts the daemon
anyway, and one that finds a daemon already serving from that directory leaves
it alone.

### The wait for a cold daemon is a setting

`WORKSPACE_DAEMON_READY_TIMEOUT` is how many seconds a per-account daemon has
to answer when it is started. The default is unchanged at 180, chosen for a
first start on fuse-overlayfs over Ceph or NFS; a healthy daemon answers in
about a second. Everything that account does waits on it, a shell included, so
it is also how long somebody with a broken daemon waits for a prompt.

A start that fails is remembered for five seconds. `docker compose up` is
hundreds of API calls, every one of them asks for the daemon, and each used to
start over and pay the whole budget again.

### A large write to a share no longer fails

Writing a big file into a shared directory could fail with `Input/output
error`, and `npm i` of a package carrying a large binary failed every time.
Four things were behind it:

- The mount asked for a three-second deadline where it meant thirty. `timeo` is
  deciseconds, and it runs from transmit rather than detecting a stall, so
  queueing more writes than the server could drain inside it failed all of them
  at once. A share asks for the kernel's own TCP default of 60 seconds now, and
  the file server answers eight requests at a time per connection rather than
  one ([ADR 0047](docs/adr/0047-a-forked-go-nfs.md)).
- A file was opened and closed once per megabyte, because NFS has no open file.
  On Windows one of those opens took between 1.3 and 12.4 seconds while npm was
  extracting the file, against 0.2ms once nothing else was writing it. A file
  now stays open for a couple of seconds after the request that used it;
  `REMOTE_DOCKER_NFS_FDCACHE` tunes how long, and `0` turns it off.
- Every attribute lookup walked the whole path twice, five times over for a
  single small file. On Windows against a share four directories deep, 4.79ms
  per `Lstat` becomes 0.42ms.
- Resolving a file handle got slower for as long as a session ran: 12us at the
  start against 10.3ms once 50,000 files had been seen, which is 1.9 seconds of
  pure CPU for one 256MB write, and the writes queued behind it ran out of the
  mount's deadline.

Measured against a real workspace: `npm i -g opencode-ai` on a plain share,
which had failed every time, completes in 120 seconds with the full 185MB
binary rather than a truncated 27MB one; `npm i` of one 185MB package went from
331 seconds to 13; and over a WAN link 300 small files went from 20.9s to 6.3s,
with the CREATE round trip falling from 34ms to 9ms. That last one falls on
every metadata operation, so a directory walk and `git status` were paying it
too.

One caveat, because it is why the mount options can look like they did nothing:
Linux keeps one RPC transport per server address, and every share of a machine
mounts from the same one. `timeo` and `retrans` are taken from whichever share
mounted first and ignored for the rest, until the workspace's daemon restarts.

### A share behaves like a bind mount

`test/probes/fsprobe` runs one fixed sequence of filesystem operations inside a
container and prints a transcript; CI runs it against a plain bind mount and
against a share from a Linux client and from a Windows client, and fails on any
difference not listed with a reason in `test/fs-conformance/`. What it and a
Windows client between them found, and what is fixed:

- Removing or renaming a symlink through a share acted on its target: `rm link`
  deleted the file the link pointed at.
- A `chmod` that dropped the owner's write bit made the file unwritable for the
  share itself, so every later write from the container failed with EACCES.
- From a Windows host, names NTFS cannot spell (`< > : " | ? *`, a trailing dot
  or space, `CON`, `NUL`) could be created and not deleted. They are refused
  with EINVAL, as native Docker refuses them.
- From a Windows client, a file a container had just created went stale on its
  first attribute change, so GNU tar wrote every file and then failed every
  utime, chown and chmod; and a create carrying a mode (tar as root, `cp -p`,
  `install`) failed with EIO, because the share root was spelled with forward
  slashes and compared raw against a backslash target.
- A container running as a uid of the image's choosing could not write into a
  `delegated` share. Every file in a share now reports mode 0666 and every
  directory 0777, owned by the workspace account as before, and a union's upper
  is created 0777
  ([ADR 0046](docs/adr/0046-a-share-reports-wide-mode-bits.md)).
- A share reported every file with one link; the real count is reported.
- Through the go-nfs fork: rmdir and rename over a non-empty directory answer
  ENOTEMPTY instead of EIO, rename over an empty directory works, a file renamed
  while open keeps its handle, and a hard link request is parsed as one.

Creating a symlink from a Windows client still fails unless Developer Mode is on
or the client runs elevated, because Windows withholds the privilege. The
container was told `EACCES` and nothing else, which is what `npm i` of any
package with a bin entry ends on; the client now says what happened and what to
do about it, once per share.

One consequence worth knowing: a share reports the workspace account as the
owner, so git in a container refuses a repository on one as "detected dubious
ownership" until `safe.directory` is set.

### A mount has two settings, `read=` and `write=`

```bash
docker run -v ./project:/app:read=cached img
docker run -v ./target:/app/target:write=ephemeral img
docker run --mount 'type=bind,src=./project,dst=/app,"consistency=read=cached,write=back"' img
```

What each word does is the table under
[Faster access to a shared directory](README.md#faster-access-to-a-shared-directory).
A mount names one or both; the rest comes from `consistencyPaths`, then
`consistency`, then the default. `ephemeral` is new: a build directory's writes
stay in the workspace and go with it. `remote status` reports bytes sent per
share.

`prefetch: eager` or `tree` (`REMOTE_DOCKER_PREFETCH`) fills a `read=cached`
union ahead of reads, either the whole tree smallest first or what the container
reads and its neighbourhood. It is off, because landing a file in the union
costs more round trips than reading it: measured on a shaped link, a cold union
reads in the plain mount's time at every latency, and a sparse read is slower.
The table is in [ADR 0045](docs/adr/0045-prefetch-follows-the-reads.md).

### A slow share can be timed

`REMOTE_DOCKER_NFS_TRACE=250ms` logs every filesystem call a share makes that
takes at least that long, with the operation, the path, and the running count
and mean for that operation. It is off by default and not installed at all when
unset. Nothing else here measured latency: a request that was merely slow said
nothing at any level, and the only evidence was on the workspace, in the NFS
client's counters.

`REMOTE_DOCKER_NFS_NCONNECT=2` to `16` tells the workspace's NFS client to open
that many connections per share. It is one setting for all shares, because Linux
keeps a single RPC transport per server address. **It needs Linux 5.3 or newer
on the workspace and nothing checks first**, so it is off unless you ask for it,
and unsetting it is the fix if a mount is then refused. Whether it is faster is
unmeasured: nothing in CI or in the bench runs with it on.

The supported workspace kernel is written down for the first time, 3.10, and
every mount option this code emits is in the table in
`core/workspace/kernel_test.go` with the kernel it needs. A test fails on one
above that floor.

### A client no longer hangs against an older workspace

Reported from the field. The client opens the cache channel and reads a
greeting; an agent predating that command runs it as a shell command instead,
and waits on a copy of the session's stdin, which the client never closes
because it is blocked reading the greeting. Both ends waited on the other.

Every handshake this client makes is bounded at ten seconds now, which protects
it against every workspace already deployed. A mount needing a capability the
workspace does not serve is refused by name instead: `write=back` and
`write=ephemeral` need the cache channel, `read=cached` on its own does not. No
version is ever the test, because the handshake is built so either side can be
older, and an older workspace serving ordinary `write=through` mounts never
opens the channel and is never told.

### Every release now carries a Windows MSI

One per architecture, beside the zips:
`remote-docker_<version>_windows_amd64.msi` and `..._arm64.msi`. It installs
into `C:\Program Files\remote-docker` and appends that to the system PATH. An
optional feature, off by default, installs a second copy named `docker.exe`
(`msiexec /i ... /qn ADDLOCAL=Main,DockerName`) and refuses when a `docker.exe`
is already installed, naming the one it found; `ALLOWDOCKERSHADOW=1` overrides
that. The MSI is unsigned, so SmartScreen will warn, and it is not in the
release's `checksums.txt`. See
[ADR 0048](docs/adr/0048-a-windows-installer.md).

### The chart upgrades across versions again

`helm upgrade` of `remote-docker-workspace` to any new version was refused as
`updates to statefulset spec for fields other than ... are forbidden`, on a
release whose storage was byte-identical: the volume claim templates carried
`helm.sh/chart` and `app.kubernetes.io/version`, and a volumeClaimTemplate is
immutable, labels included. They now carry only labels that do not move.

### Leaks, hangs and smaller fixes

Five resources were acquired and never handed back, found by auditing for one
shape: a release that is conditional, or that cannot reach the thing it frees.

- Standing by released one file watch per share rather than the tree, so every
  directory below the top stayed registered with nothing able to remove it: a
  64KB buffer each on Windows, an open descriptor per file on macOS. It also
  left a renamed directory's subtree reporting changes under its old path.
- A released share kept its prefetch sender ticking for the life of the session.
- A machine-backed workspace leaked one `wsl.exe` hold per failed connection,
  each keeping the machine awake.
- A reverse forward was closed by address rather than by identity, so one
  session's teardown could take a second session's listener, and an accept error
  left the port refused to every reconnect for the life of the agent.
- A WebSocket that died before it was accepted parked its handler forever.

The rest:

- A workspace that accepted a connection and then answered nothing wedged the
  session until `remote restart`: the client's own Docker API calls carried a
  context that nothing enforced, so one hung forever and took port forwarding
  and the idle-release check with it.
- A non-pty `ssh workspace <command>` withheld its exit status until the client
  closed its stdin, so `ssh workspace true` from a terminal hung although the
  command had exited. Our own client never tripped this.
- Connecting waited out the workspace's 60-second key poll, because the account
  store held its write lock across `useradd` for every enrolled account and
  public-key authentication reads through that same lock. Revoking an account
  could also change a key list another connection was reading.
- One machine waiting on a cold daemon stalled every port forward on the
  workspace: working out which port a machine's existing volumes need can take
  90 seconds, and the port record was locked for the whole question.
- Preparing a cache for one directory froze every other cache request on the
  workspace, for every account, until that directory's union had mounted. A
  workspace whose union server stopped answering also accumulated a goroutine
  and an OS thread every two seconds for as long as the agent ran.
- Closing a session could leave a local port open behind it, and a share rebuilt
  on connect left its descriptor cache holding files open, one of which can be a
  file a container is mid-write.
- A forwarded UDP flow lived until the container stopped, so a sender whose
  source port changes per datagram, which is what a resolver does, left a
  goroutine, a 64KB buffer and an SSH channel behind per datagram. A flow that
  has carried nothing for two minutes is closed now
  ([ADR 0038](docs/adr/0038-udp-crosses-the-tunnel.md)).
- `remote-dockerd healthcheck --docker-socket` tested the named socket for
  presence and then asked the default one whether it was healthy.
- `remote machine stop`, `start` and `rebuild` stopped the default workspace's
  session whichever machine was named, and `rebuild` and `status` ignored the
  CPU count, memory, rootfs, port and account a machine was created with.
- Adding a named workspace to a config that had only an unnamed one carried four
  of its fields across and left the rest, `machine` among them, as a base under
  every entry, so `remote rm <new>` would destroy the old one's machine.
- A share whose mode needs a union, on a workspace that cannot make one, is
  refused naming the word that asked for it rather than a mode nobody wrote, and
  offers `write=through` as the remedy.

### Upgrading

- Docker's own words still work, as aliases: `consistent` and `default` are
  `read=direct,write=through`, `cached` is `read=cached,write=through`,
  `delegated` is `read=cached,write=back`.
- **Each account's daemon container is recreated once**, for the exec-root
  tmpfs and the dropped TCP listener. Anything running inside it is killed. Its
  images, containers and volumes are on a volume that container does not own,
  and survive.
- **A volume created by a build from `main` may carry `nconnect=8`**, which a
  workspace older than Linux 5.3 refuses outright, and a volume's driver options
  are immutable. `docker run` replaces such a volume by itself; a container that
  already exists is only started, and keeps it:

  ```bash
  docker compose down && docker compose up -d   # or: docker rm -f <container>
  ```

  A volume left behind by a container that is gone is removed by
  `remote-docker remote gc`, and rebuilt on the next run. No release ever asked
  for `nconnect`.
- **The first chart upgrade past this one needs the StatefulSet deleted once**
  with `--cascade=orphan`: an existing release still carries the old volume
  claim template labels, and removing them is itself a refused change. Pods and
  PVCs survive it and the recreated StatefulSet adopts them.
- **A union revalidates every 60 seconds rather than every second.** Its lower
  carries the share's read mode now instead of a fixed `actimeo=1`. An edit to
  an existing file still arrives at once through the watcher; a file created or
  deleted here can take up to a minute to appear in a listing unless watching is
  `coarse`, as under `read=cached`.

## 0.6.0 — 2026-09-03

### A shared directory can stop revalidating every attribute

Reading a project through the share costs a round trip per file per second,
because the mount revalidates any attribute older than that. Over a link with
real latency that is the whole cost: measured on a GitHub runner over 300
files, reading them takes 0.4s unshaped, 59s at 40ms RTT and 292s at 160ms,
while a 10mbit link costs almost nothing. Latency, not bandwidth.

Docker already has a word for the fix, and every client already parses it:

```bash
docker run -v ./project:/app:ro,cached
docker run --mount type=bind,source=./project,target=/app,consistency=cached
#  compose:  consistency: cached
```

`cached` says the container may cache read data and directory structure, and
that this machine is authoritative. Here that becomes a long attribute cache
on the NFS mount. What keeps it coherent is the watcher: an edit here is
replayed into the workspace as a real syscall, which refreshes exactly the
inode that changed. So `cached` needs watching on, and asking for it without
says so rather than serving a mount that goes stale.

Measured on the same run: 292s becomes 98s at 160ms RTT, 59s becomes 24s at
40ms, and the 1,888 attribute revalidations behind those numbers become 12.
What is left is the files' own bytes, which no cache can avoid fetching.

Per workspace as `consistency`, per directory as `consistencyPaths`, and
`REMOTE_DOCKER_CONSISTENCY` for a CI run. A mount outranks a rule, a rule
outranks the workspace setting. Switching costs a volume rebuild and no
migration.

### And `delegated` is a cache over the mount, in both directions

What `cached` cannot remove is the file's own bytes: a live mount has to fetch
what it is asked for, which was 300 reads and 422 permission checks in every row
above. `delegated` keeps a cache on the workspace beside that mount, so a file
it holds costs the workspace's own disk and a file it does not is read over the
mount as usual.

That "either way" is the whole design. Nothing waits for the copy, because a
file the cache has not got yet is still correct; a project bigger than the
cache budget still works, just partly cached; and a directory the watcher does
not cover is simply read live rather than cached wrong.

Measured on a GitHub runner over the same 300 files as the rows above:

| RTT | `consistent` | `cached` | `delegated` |
|---|---|---|---|
| read 300 files at 160ms | 164.47s | 98.12s | **0.08s** |
| write at 160ms | 74.00s | 49.43s | **0.08s** |
| container start at 160ms | 1.10s | 1.10s | **0.15s** |

The read column stops tracking the latency knob entirely, which is what a cache
over a mount is for, and the mount is asked for nothing at all during it — where
`cached` still pays 300 reads and 422 permission checks it cannot avoid. Start
does not grow, because a container never waits for the fill.

It is a two-way cache rather than a snapshot. An edit here reaches a running
container, a file you delete disappears from it -- which nothing in this project
has managed before -- and what the container writes comes back to you within a
few seconds. When a file changed in both places the newer write wins, with the
clock difference between the two machines measured rather than assumed, and the
conflict is reported by path either way. Nothing is written back at all until
the cache is complete, because a file that was never copied over cannot be told
from one the container created.

The cache is filled over a compressed stream where the workspace can read one,
which it announces when the channel opens — so an older workspace is sent a
plain tar rather than something it would refuse. zstd, which compresses a source
tree harder and faster than the alternatives in the standard library.

It needs file watching on, and it needs `fuse-overlayfs` where the account's
daemon runs -- the workspace's own image, which is what a per-account daemon
should be running anyway. The workspace says whether it can, and the mode is
refused by name with the remedy rather than failing half way through a
container start.

### Hot reload works properly in a delegated share

The oldest open problem in this project: a container watching a shared directory
sees no inotify events, because NFS carries no change notification. In a
delegated share it now does -- and as the real event rather than an
approximation of one, because the workspace writes your change through the same
filesystem the container is reading. Measured: `IN_MODIFY`, `IN_CLOSE_WRITE`
and, for the first time, `IN_DELETE`.

Still unsolved for `consistent` and `cached`, which are mounts and have no local
filesystem in the path.

### A share no longer goes stale, and chmod reaches the file

A file's identity on the wire was a hash of its path, and one file has several
spellings, so the number moved under a live handle and the client treated the
file as replaced: `Stale file handle` against a mount that was working. It is
now the identity the machine keeps -- device and inode on Unix, volume and NTFS
File Reference Number on Windows.

Separately, every attribute written through a share was accepted and discarded,
so a file created with an executable mode came back without it.

Together they are what stopped a compiler and linker working on a shared
directory.

**Upgrading:** the identity a file reports changes with this, so a container
holding a share across the upgrade sees its files as replaced. Restart
containers that have one mounted. The protocol between client and agent is
otherwise unchanged -- an older agent is refused the cache channel by name and
reports no clock, both of which the client already expects.

### A session lets go of the workspace without taking the endpoint

An idle session used to exit after 30 minutes and take the Docker endpoint with
it. `remote-docker`'s own commands start a new one, so it looked self-healing,
but compose, buildx, Testcontainers and IDE plugins connect to a path and got
`no such file or directory` with no way back.

Two tiers now:

- `daemonStandby`, 30 minutes by default, drops the connection and the file
  watches and keeps the endpoint. The next request wakes the session.
- `daemonIdle` still ends the process, and is off unless asked for.

`0` means the default, not never; a negative duration is never.

### Known: a timestamp set through a share is not applied

`touch` from inside a container does not move the file's mtime on your machine.
Applying it loops: the agent makes a container's watcher fire by touching files
through that same share, so the change comes back as an edit and is replayed
again.

### The workspace chart can mount volumes you own

`persistence.graph.existingClaim` and `persistence.state.existingClaim` mount a
claim you created instead of generating one. Unset changes nothing.

`volumeClaimTemplates` are immutable, so `size` only applies to a claim that
does not exist yet. Harmless until the claim is recreated -- a restore, a
rebuild, a new cluster -- which is what the template is read for.

Expanding a volume needs none of this: a PVC's size is mutable wherever the
StorageClass allows it, and the filesystem grows under a running pod.

### The numbers are reproducible now

`test/bench.sh` walks, reads and writes a project-shaped tree through a real
session, with netem shaping the workspace's loopback for both delay and rate,
and reports the NFS per-operation counts beside the wall-clock. It runs from a
pull request labelled `bench`, or on request: it is a measurement, not a gate.

## 0.5.1 — 2026-08-26

### A workspace path works from Git Bash too

The two changes in 0.5.0 did not compose. Git Bash converts BOTH halves of a
`-v`, and only the container side can be restored blind, so
`-v /lib/modules:/lib/modules:ro` -- the command kind issues, and the one you
would type to test it -- arrived with a source under the Git installation and
matched none of the workspace's declared paths. It worked for kind, whose flags
never pass through a shell, and failed for the person checking the same thing by
hand.

The client now offers the other reading of such a source and takes it when the
workspace declared that path and this machine does not have it. Restoring it
blind is not possible: `C:\Program Files\Git\etc` is what Git Bash makes of
both `/etc` and `/c/Program Files/Git/etc`.

## 0.5.0 — 2026-08-26

### The workspace no longer logs a tini warning that means nothing

Starting a workspace printed `Tini is not running as PID 1 and isn't registered
as a child subreaper`, which reads like a fault and is not one: that tini is the
one dind's entrypoint starts for dockerd, under the agent, and the orphans it
mentions reparent to PID 1 -- the workspace's own tini, whose job is reaping
them. It is registered as a subreaper now, so it collects its own subtree and
says nothing.

### A bind may name a path the workspace owns

A tool that builds its own `docker run` flags cannot be told to spell them
differently -- `kind` hardcodes `-v /lib/modules:/lib/modules:ro`, meaning the
DAEMON's modules tree, while every bind source here means a path on your machine.
It failed on the client, and creating the directory to silence it delivered an
empty tree to the node.

Paths listed in `WORKSPACE_DIND_MOUNTS` are now resolved by the workspace's own
daemon instead of being exported from your machine
([ADR 0041](docs/adr/0041-the-workspaces-own-paths.md)). Nothing new to set: the
operator already declares those mounts, and the client learns them at connect.
A source your machine also has still wins, and a typo still fails, because it
matches nothing.

Two smaller changes come with it. `WORKSPACE_DIND_MOUNTS` is now read in
shared-daemon mode as well, where it declares without mounting -- so a malformed
value that was silently ignored there now fails at startup. And a mount whose
source is not on the workspace is refused rather than mounted: docker creates a
missing bind source, so a typo used to hand the daemon an empty directory and
surface inside a container much later.

### `-v` works from Git Bash

Git Bash rewrites arguments before this program starts, and it cannot know that
`-v` has two halves meaning different things -- so `-v /c/Users/you/x:/app`
arrived as `C:\Users\you\x;C:\Program Files\Git\app` and the mount failed naming
a path nobody typed. The container side is restored now
([ADR 0040](docs/adr/0040-git-bash-mangles-argv.md)), and the source keeps the
Windows spelling Git Bash correctly gave it.

Only `-v`, and only where the shape proves the rewrite happened. `-w /src` and
`-e PATH=/usr/bin:/bin` are mangled too and are not repaired: for those,
`MSYS_NO_PATHCONV=1` or a leading `//` still works. `--mount` was never affected.


## 0.4.0 — 2026-08-22

### Single files can be bind mounted

`-v ./nginx.conf:/etc/nginx/nginx.conf` was refused outright, which anyone
bringing an existing compose file met immediately. It works now, and only that
file is shared, not the directory holding it
([ADR 0039](docs/adr/0039-a-single-file-is-a-one-file-export.md)). It needs
Docker 26 or newer on the workspace, and says so when it is older.

Sockets, devices and FIFOs are still refused, now with the reason: what crosses
a file share is the name, not the kernel object behind it. That was always true
of a socket inside a shared directory too, and the old message ("not a
directory") hid it. README now lists what cannot be bind mounted, which was
written down nowhere before.

### Two fields left the workspace-info reply

`WORKSPACE_MOUNTPOINT` and `WORKSPACE_MOUNTED` described the `~/workspace`
convenience mount deleted in 0.2.0. They were still sent on every connection
while nothing set or read them. Anything parsing that reply keeps working:
unknown keys have always been carried through rather than rejected, so an older
agent's copies are still accepted.

## 0.3.1 — 2026-08-19

### Release archives carry an SBOM and third-party notices

The workspace image and the Helm chart have been published with an SPDX SBOM
since they existed; the archives people actually download had none, and now get
one each beside them on the release page. They also carry
`THIRD-PARTY-NOTICES.md`: every module linked into the binary with its licence
text, which Apache-2.0 asks for and which the MPL-2.0 components reached through
buildx require.

## 0.3.0 — 2026-08-19

### Two people can publish the same port

`-p 8080:80` was first come, first served on a workspace where everybody shares
one daemon: the second person got `port is already allocated`. The workspace now
publishes on a port of its own choosing and your machine keeps the number you
asked for, so both work. So does `-p 8080:80 -p 9090:80`, and so do two machines
of one account.

On the workspace, `docker ps` reports the port it picked, so anything reaching a
service there without going through the tunnel has to look it up. The clash
moves to your own machine: two of your own containers asking for 8080 get the
same error as before, from the client instead of the daemon.

### Published UDP ports work

They never did in any earlier version, because SSH forwards TCP and nothing
carried datagrams back. They now travel through the same connection as
everything else, with no port, setting or flag to turn on
([ADR 0038](docs/adr/0038-udp-crosses-the-tunnel.md)).

Datagrams ride inside the SSH stream, so a delayed one delays those behind it:
unremarkable for DNS, syslog or metrics, and not the same as a real UDP path if
you are measuring latency. A workspace running an older agent carries none, as
before, rather than failing.

### A container label can no longer ask for unlimited local ports

Which local ports a client opens comes from a label on the container, and with
one daemon for everybody any account can write one. A label is now capped at
1024 ports, which no real publication reaches. `docs/threat-model.md` flow 5 has
the reasoning.

### Per-account daemons can be given a registry configuration

A workspace with a private or insecure registry mounts `daemon.json`, or a CA
under `/etc/docker/certs.d`, into its own daemon. Each account's daemon does its
own pulling and saw none of it, so a registry that worked on the workspace
failed inside every account.

```yaml
WORKSPACE_DIND_MOUNTS: /etc/docker/daemon.json:/etc/docker/daemon.json:ro
```

Comma-separated, `source:destination[:ro]`, both absolute. The README has the
two
traps: `storage-driver` or `hosts` in that file collides with the flags the
agent
passes, and the change reaches an account that already has a daemon once that
account has nothing running.

### A refused connection says what was actually wrong

The client used to answer every refused tunnel port with "another session for
this account may still be open". It cannot know that — SSH's refusal carries no
reason — and in the case that prompted this it was wrong, sending somebody after
a session that did not exist while their daemon was down. It now asks the
workspace and prints the answer, with the one thing worth trying under it.

Two other messages were guesses in the same shape: a 404 from a reverse proxy
named a `--ws-path` setting that does not exist, and a workspace that could not
read which port a machine's volumes need handed out a different one instead of
saying so.

### A broken per-account daemon repairs itself instead of looping forever

A daemon that would not start blocked every session for that account, and stayed
broken: the agent would only rebuild one after proving nothing was running
inside it, which it asked the daemon that was down. A daemon that is not running
no longer counts as busy, so it gets rebuilt, keeping its images and containers.

It also no longer carries a restart policy — the agent starts it when its
account
connects and is the only thing that starts it — so after a workspace restart an
account's detached containers come back when that account next connects rather
than immediately. Switching a workspace to one shared daemon now stops the
per-account daemons it leaves behind, without removing them.

### Known: compose projects collide between two machines

One account used from two machines shares a daemon, so the same compose file
from both is one project: they recreate each other's containers, or, if the
paths match, one silently serves the other's files. Give each machine its own
`COMPOSE_PROJECT_NAME`. The README has it, and
[ADR 0029](docs/adr/0029-one-account-many-machines.md) records why neither
namespacing nor detection is built.

## 0.2.2 — 2026-08-14

### Security: the Kubernetes pod no longer mounts a ServiceAccount token

**Upgrade if you run the Helm chart.** A projected token is mounted at mode
0644, and an enrolled account gets a shell in that container as its own uid, so
any account able to run containers could also read the pod's cluster identity
and act as it against the API server. The agent never calls the Kubernetes API,
so the chart sets `automountServiceAccountToken: false` and there is no token in
the pod. There was no Role or ClusterRole before and there is none now, so what
an attacker gained depended on what your namespace's default ServiceAccount can
do.

`helm upgrade` is the whole fix. Nothing else in an install changes, and no
client or workspace setting is affected.

### The Android build can resolve a hostname

It could not, and the error named an address nobody had configured:

```
lookup docker.lhns.de on [::1]:53: ... connection refused
```

Android has no `/etc/resolv.conf`, so Go's own resolver had nothing to read and
fell back to loopback, where nothing answers. DNS there belongs to the system
resolver, and reaching it means linking the system libc, so that target is now
built with the NDK. Nothing else changes, and no other platform is built any
differently.

Confirmed on a phone on 2026-08-14: a session over `wss://` and a container,
from Termux. CI still runs nothing on Android, so what it checks is the file —
that the binary is loadable there and links the system libc, which is what makes
DNS work.

**There is an `android_amd64` archive again**, for emulators and Chromebooks.
It was left out because it would have required exactly this.

### The threat model covers the WebSocket transport and Kubernetes

[`docs/threat-model.md`](docs/threat-model.md) had not been revisited since a
workspace could be reached through a reverse proxy or run in a cluster. It now
models both, says who each control defends against, what is deliberately not
modelled, and what the project's artifacts are signed with. The ServiceAccount
token above is what writing it turned up.

**One limit is written down rather than fixed.** With one daemon for everybody
(`WORKSPACE_PER_USER_DIND=false`), the NFS exports are bound in the namespace
account shells run in, so an account can reach another's export with an ordinary
socket. No forwarding rule can prevent that, because no forwarding is involved.
The default mode binds each export inside its own account's namespace and the
test suite now asserts that no shell can reach it there.

## 0.2.1 — 2026-08-14

### The published Helm chart is signed

Nothing in the binaries or the image changed. The 0.2.0 chart was pushed
unsigned, because the signing step authenticated to the registry the way helm
does and cosign reads the docker credential store, so `cosign verify` on
`ghcr.io/lhns/charts/remote-docker-workspace:0.2.0` fails. It works from 0.2.1
on.

Charts built from a commit rather than a tag are published too, as
`0.0.0-dev.<short-sha>`, so a specific commit can be installed with
`--version 0.0.0-dev.abc1234`. They sort below every release, so an install
that names no version never picks one up.

## 0.2.0 — 2026-08-14

### Run a workspace on Kubernetes

```bash
helm install ws oci://ghcr.io/lhns/charts/remote-docker-workspace \
  --set ingress.host=ws.example.com \
  --set-file authorizedKeys.alice=$HOME/.ssh/id_ed25519.pub
```

One privileged pod, its image store and its host keys on volumes of their own,
reached through an ordinary Ingress. No load balancer and no node port: the
tunnel is an HTTP upgrade, so a cluster that gives a namespace nothing but an
ingress is enough.

- **Installed on a real cluster by CI on every change** — kind, ingress-nginx,
  and the client reading a file from the runner inside a container in the
  cluster.
- **Only ingress-nginx and kind's local-path storage are proven.** The chart's
  annotations for other controllers are suggestions, and its default storage
  driver is a guess about your volumes: `fuse-overlayfs`, because overlay2
  refuses to start on Ceph- and NFS-backed storage, which is a daemon that never
  comes up rather than a warning. On local or block volumes, `dockerdArgs: ""`
  is faster.

The chart and the workspace image are now signed with cosign, keyless, and carry
SBOM attestations. Nothing published by this project was signed before.

### Reach a workspace through a reverse proxy

The agent serves SSH over a WebSocket as well as over TCP, so a workspace can be
reached on 443 through any HTTP reverse proxy instead of needing an SSH port
open to it:

```
remote-docker remote create dev --host wss://dev.example.com --user alice
```

`host` now takes a scheme — `ssh://`, `ws://` or `wss://` — and a bare host
still
means SSH on 2222, so nothing already configured changes. `--ca-file` verifies a
proxy holding a private certificate; `--insecure` accepts any certificate, for
one workspace. Neither changes whether the session is authenticated: the
workspace's host key and your own key do that inside the tunnel, as they do over
TCP.

The agent never terminates TLS and has no certificate settings, so there is
nothing to renew and nothing to expire. It listens on `:2280` alongside SSH on
`:2222`, and `--ws-addr ""` turns it off. Upgrades are accepted on any path, so
the proxy may route on one or not.

- **Proven in CI on every change**, with a real nginx in front: a session
  through it, a bind mount resolving (which is the reverse tunnel working
  through the proxy), and the agent dropping a connection whose peer stopped
  answering.
- **Only nginx has been tested.** Any proxy that forwards WebSocket upgrades
  should work; none other has been run.

### Sessions and mounts survive drops that used to strand them

Three faults, each of which presented as something other than what it was:

- **A workspace kept the tunnel port of a client that had vanished.** A client
  whose network dropped without closing anything left a connection that was dead
  and looked alive, so its reconnect was refused the only port its volumes can
  mount from. It presented as `docker compose up` failing with `connection
  refused` against a port nothing on screen explained. The workspace now bounds
  how long a connection may go unanswered.
- **Reconnecting minted new NFS file handles**, because the file server was
  built per connection rather than per session.
- **Restarting the client stranded every running container** with `Stale file
  handle` against a mount that still looked fine. The handle for a share's root
  is now derived from the export path, so a new process can answer for it.

Measured while proving those, and worth knowing:

- **Docker refcounts a volume's mount.** A mount that has gone wrong stays wrong
  until the last container using it is gone, which is why `compose down && up`
  cured it where restarting the session did not.
- **A container holding a file open across a client restart still gets
  `ESTALE`** on that descriptor. There is no path lookup left to retry, and that
  is correct rather than fixable.
- **A mount into a port that accepts nothing costs about 180 seconds** before it
  fails, not the 60 the mount options imply.

The workspace also reads a machine's tunnel port back off that machine's own
volumes when its record of it has been lost, so volumes made for it still mount.

### One account, used from more than one computer

An account can be enrolled for several machines at once, and each keeps its own
view of its own files. The daemon is shared, so containers and images are the
same from either machine, which is the point of using one account from both.
What is not shared is anything derived from a machine's filesystem: the NFS
export, the tunnel port behind it and the volumes that name it are per machine.
The machine is identified by the digest of the key the workspace already
authenticated, so it cannot be claimed by sending a different one.

Three defects were fixed with it, each reachable by opening the client on a
second computer:

- **A second machine's failed bind deleted the first machine's live port
  reservation**, after which any other account on a shared daemon could reach an
  NFS export that authenticates nobody. A reservation now belongs to the session
  that took it and is released with a token, not by name.
- **A dropped tunnel was detected and then handed out anyway.** The keepalive
  closed the connection and told nothing, so every later request got the dead
  one and failed as though the workspace had refused. `remote restart` was the
  only way out, and it refused too. A dead connection is now dropped rather than
  asked whether anything still depends on it.
- **A probe waited on the transport's clock**, so a link that stopped carrying
  traffic without breaking — a laptop suspended, a NAT idling the flow out —
  took minutes to notice rather than seconds.

Proven by `test/two-clients.sh` on every change: two client machines, one
account, each reading its own file through its own bind mount, both seeing a
container the other started, and a collection on one leaving the other's volumes
alone.

### Commands fail in a way you can act on

- **`docker run` with nothing configured says so.** It used to report the stock
  Docker CLI's "cannot find the file specified" against a named pipe, while
  `remote status` in the same terminal gave the real reason. Both failure paths
  were being discarded.
- **A container's exit code is yours again.** This binary is the Docker CLI, so
  `docker run ...; echo $?` has to answer what the container answered; it was
  collapsing every status to 1, and printing a bare `remote-docker:` line when a
  container exited non-zero. One part of docker's contract still cannot be
  matched, and the code says so: Ctrl-C exits 1 rather than 130, because the
  error docker uses for it is unexported.

### A workspace can now be a machine on your own computer

`remote machine create <name>` provisions a Linux system here and registers it
as an ordinary workspace: `remote ls` lists it, the docker context is created
for it, and bind mounts, published ports and streams work exactly as they do
against a host somewhere else. `remote rm` removes the workspace and destroys
the machine with it. This is the answer to "I have no Linux host to point at",
which on Windows is most people.

Nothing is installed into a machine and no package manager runs on any path.
The machine IS the workspace image's filesystem — the same artifact CI builds
and tests on every push — so changing versions replaces it rather than upgrading
it, and there is no half-finished install to be in. `remote machine rebuild` is
therefore not a repair mode: it is the ordinary path run again. It discards the
images and containers inside the machine; your files are never at risk, because
they live on your machine and are served to it.

- **WSL backend: proven end to end in CI** on every change, on a Windows runner.
  Create, a `docker run` with a bind mount from the Windows side, idempotent
  create, surviving stop and start with its containers, a background session
  outliving three minutes of idleness, and `rm` taking the distribution with it.
- **Hyper-V backend: shipped and NEVER EXECUTED.** No CI anywhere offers
  Hyper-V and nobody working on this has it. Its decisions are unit tested as
  far as a string can be and everything past `powershell.exe` is unproven.
  `docs/testing-machines.md` is a runbook for whoever runs it first. Do not
  believe it works.
- **`remote machine create` needs nothing but a name.** It pulls the workspace
  image and flattens it into the machine's filesystem, cached by digest, so a
  second machine or a `rebuild` costs nothing; `--rootfs` builds from a file you
  supply instead. Nothing extra is published for this: a container image IS a
  rootfs, so the artifact the container deployment already uses is the artifact
  a machine is built from, and the registry picks the right architecture.

Four things were found by measurement while building this, each of which had
presented as an unexplained refused connection (ADR 0026):

- `docker export` writes a filesystem, not an image: `ENV` and `PATH` are not in
  the tarball, so a machine's environment has to be restored explicitly.
- WSL2's localhost relay did not carry the connection at all on the runner. A
  machine is reached at its own address.
- That address is handed out at boot, so it is asked for at every connection and
  never stored.
- A machine with nobody in it shuts down, and neither an open TCP connection nor
  a command that runs and exits counts as somebody. A session holds its machine
  open for as long as it is connected.

### The Swarm stack file does less

Four settings that only restated Docker's own defaults are gone: one replica,
restarting on failure, and a placement constraint that is not needed on a
single-node swarm and never scheduled anything without a label somebody had to
know to add.

The SSH port is published through the routing mesh rather than `mode: host`.
The privileged child joins the task's network namespace, so the mesh delivers
where it is listening; host mode is still worth setting if you want the
client's own address to survive, and the file says so.

**If you run a swarm of more than one node, pin the service yourself.** The
binds are directories on one node, so a task rescheduled elsewhere gets new
host keys and new uids, which moves each account's tunnel port. That was the
constraint's job and it is now yours.

### Under the hood, with nothing to notice

The repository is five Go modules rather than one, so the client and the agent
each build without the other's dependencies, and the shared code between them
has no third-party dependency at all. The transport, the tunnel protocol and
half-closing a stream moved into modules both ends share, which found four
latent bugs where the two copies had drifted — including opposite answers to
what half-closing means. Nothing about this is visible from outside; it is here
because a release compared against the last one otherwise looks like it changed
a great deal.

The README and the architecture records were checked against what the code and
the outside world actually do, rather than trusted. Two claims had expired
without anyone noticing: that embedding Compose would pin the Docker CLI back a
major version, which stopped being true when Compose v5 shipped, and that
Windows had no standalone Docker CLI, which `winget install Docker.DockerCLI`
disproves. Both had been quoted as current fact in the README and in `--help`.

## 0.1.0 — 2026-08-11

The first release. There is no earlier version to compare against, so what
follows is what the thing is rather than what moved.

### The client is the Docker CLI

`remote-docker run`, `remote-docker ps`, `remote-docker compose up` are the real
Docker commands with their real flags, talking to a remote daemon. Rename the
binary to `docker` and they are spelled the way they are everywhere else — that
rename is the entire installation, with no code behind it and nothing to put on
PATH ([ADR 0024](docs/adr/0024-the-docker-cli-is-the-root.md)).

The Docker CLI, Buildx and Compose v5 are embedded, so `docker build` is
BuildKit and `docker compose up` works, from one file, on a machine where
nothing can be installed ([ADR
0009](docs/adr/0009-embedding-the-docker-cli.md)).

Everything of this program's own lives under `remote`: `remote ls`,
`remote create`, `remote status`, `remote start`, `remote stop`, `remote gc`,
`remote enroll`.

### Your directories are really mounted

A bind mount naming a path on your machine is rewritten into an NFS volume that
the workspace daemon mounts for itself, from an NFS server running inside the
client, over a reverse tunnel in the SSH connection
([ADR 0002](docs/adr/0002-nfsv3-as-the-file-transport.md),
[0003](docs/adr/0003-client-serves-workspace-mounts.md),
[0006](docs/adr/0006-per-bind-nfs-volumes.md)).

- Not copied and not synced. A write in a container lands on your disk.
- Any path you can read, not only the working directory.
- **Read-only stays read-only.** `-v src:/w:ro` and `--mount …,readonly` both
  survive the rewrite, and the integration suite asserts that the container is
  refused *and* that nothing appeared on your machine.
- Published container ports become reachable locally as containers start
  ([ADR 0008](docs/adr/0008-published-ports-reach-the-client.md)).
- File changes made on your machine can be replayed inside the workspace as
  real syscalls, so watchers in containers fire
  ([ADR 0016](docs/adr/0016-replaying-change-events-as-real-syscalls.md)). Off
  by default; see `--watch`.

### Workspaces are docker contexts

`remote create` writes a docker context, `remote use` selects it, and
`--context` chooses which workspace a docker command talks to. A context this
program did not create is left completely alone — no session opened, no
`DOCKER_HOST` set — so a machine with a real Docker Desktop keeps working.

Sessions run in the background with no terminal held open, are shared between
commands, connect on demand, and disconnect when idle
([ADR 0015](docs/adr/0015-connections-on-demand.md),
[0017](docs/adr/0017-a-background-session-per-workspace.md)).

### The workspace is one binary

`remote-dockerd` replaces sshd, sudo and the shell scripts that came before it.
It provisions one unix account per enrolled public key, serves SSH itself, and
supervises the daemon ([ADR 0010](docs/adr/0010-go-ssh-server-agent.md)).

- **A dockerd per account** by default, so accounts do not see each other's
  containers ([ADR 0019](docs/adr/0019-a-dockerd-per-account.md)). A single
  shared daemon remains supported
  ([ADR 0012](docs/adr/0012-shared-dockerd-across-users.md)).
- Runs **as a container** (`deploy/docker-compose.yml`), **on Swarm**
  ([ADR 0013](docs/adr/0013-self-elevation-instead-of-a-launcher.md)), or
  **directly on a VM** under systemd
  ([ADR 0025](docs/adr/0025-the-agent-as-a-guest.md)).
- Enrolled keys become unix accounts named `rd-<account>`, so the workspace
  does not take names in a machine's own passwd file.

### Platforms

| | client | workspace agent |
|---|---|---|
| Linux amd64 / arm64 | yes | yes |
| Windows amd64 / arm64 | yes | — |
| macOS amd64 / arm64 | yes | — |
| Android arm64 | yes | — |

Android is its own build target, not the Linux one: Android requires
position-independent executables and rejects the Linux binary's TLS alignment
([ADR 0023](docs/adr/0023-running-where-the-loader-is-not-us.md)).

### Security

[`docs/threat-model.md`](docs/threat-model.md) states what is trusted, what is
not, and where the checks are, per flow, with the accepted risks named rather
than buried. The load-bearing ones:

- Reaching the local endpoint **is** the authorisation. It is owner-only and
  never a TCP port.
- The NFS export answers `AuthFlavorNull`; loopback-only binding and per-account
  port ownership are the entire control.
- A per-account daemon is **separation, not isolation**. Each runs privileged.

### Not proven

Kept honest deliberately. Everything above is exercised end to end in CI
against a real dind daemon and a real kernel NFS mount, except:

- **Swarm itself.** The elevation mechanism is tested; the Swarm wiring —
  templated task names, `mode: host` publishing, placement — needs a real
  cluster.
- **macOS, entirely.** Cross-compiled on every push, executed never. The
  endpoint code and the kqueue file-watching backend are where it genuinely
  differs.
- **Windows beyond unit tests.** The named-pipe endpoint and process handling
  are unit tested on every pull request; no Windows machine has taken a session
  end to end, because the integration suite needs a Linux kernel's NFS client.
- **Android beyond running.** `status`, `start`, `stop` and `docker run` work on
  a real device; no automated test runs there.
- **systemd.** The unit file ships and is not exercised; `test/vm.sh` starts the
  agent directly.
- **`coarse` watch mode**, and watching at scale — the budget and exclude list
  are unit tested against a fake backend, and nothing has run a watcher over a
  10,000-directory tree.
- **The release pipeline.** No tag has been pushed. This is that tag.
