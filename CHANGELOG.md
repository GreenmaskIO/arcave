# Changelog

## v0.1.0 — 2026-12-10

**arcave 0.1.0 is the first release of arcave: ephemeral environments and branching on the infrastructure you already run.**

arcave grows out of [Greenmask](https://github.com/GreenmaskIO/greenmask). Greenmask provisions databases at the logical level: an anonymized subset of production, dumped and restored. arcave provisions at the physical level, and the whole infrastructure rather than one database. That matters more now that agents write the code: they need environments close to production, and development already runs on infrastructure of its own, not on production's.

arcave saves the whole live state of a running environment — its data, its services and its configuration — and puts it back in one command. [Docker Compose](https://www.greenmask.io/docs/arcave/providers/compose/overview/) is the one provider supported so far.

> [!WARNING]
> arcave is in heavy development. We are actively refining its commands, output
> and storage format, and will likely introduce major breaking changes prior to
> a stable release.

![arcave: savepoint, break, rollback](https://raw.githubusercontent.com/GreenmaskIO/arcave/v0.1.0/docs/assets/demo/base-cycle.gif)

```shell
arcave savepoint create before-migration
# ...run the migration, the test suite, the agent...
arcave rollback before-migration
```

### What arcave does

- **[Whole-project savepoints](https://www.greenmask.io/docs/arcave/concepts/savepoints/)**: every volume, every container's filesystem and the compose spec, in one savepoint.
- **[Rollback with a way back](https://www.greenmask.io/docs/arcave/concepts/rollback/)**: a rollback first saves the state it replaces, and restores it if it fails.
- **[Environments from any savepoint](https://www.greenmask.io/docs/arcave/reference/cli/up/)**: `arcave down` removes the environment, `arcave up` builds it again.
- **[Sessions and branching](https://www.greenmask.io/docs/arcave/concepts/sessions/)**: independent lines of savepoints in one project; fork one to branch off it.
- **[Consistent capture](https://www.greenmask.io/docs/arcave/providers/compose/capture_modes/)**: services are stopped for a savepoint by default, or paused, with hooks to checkpoint first.
- **[Incremental volume backups](https://www.greenmask.io/docs/arcave/providers/compose/backends/)**: the `cdc` backend, built on [restic](https://restic.net), writes only the chunks of a volume that changed since the last savepoint.
- **[Deduplicated images and container layers](https://www.greenmask.io/docs/arcave/providers/compose/images_and_layers/)**: an image and the data containers' writable layers share are stored once in your storage, however many savepoints hold them.
- **[Your storage, encrypted](https://www.greenmask.io/docs/arcave/concepts/storage/)**: a local directory, S3, Azure Blob or SFTP, optionally encrypted with your age key — the post-quantum keys `age-keygen` makes by default as well as X25519 ones.
- **[Built for agents](https://www.greenmask.io/docs/arcave/reference/mcp/)**: `arcave mcp` serves savepoints, rollback and sessions as MCP tools.

It is made for [testing destructive migrations, prod-like data, agents in a sandbox and a session per git branch](https://www.greenmask.io/docs/arcave/use_cases/), each a step-by-step walkthrough.

### Get started

```shell
curl -fsSL https://greenmask.io/arcave/install.sh | bash
```

Then follow [Getting started](https://www.greenmask.io/docs/arcave/getting_started/). arcave runs on Linux and macOS, against Docker 25 or newer, or Podman; see [Requirements](https://www.greenmask.io/docs/arcave/providers/compose/requirements/) and [Limitations](https://www.greenmask.io/docs/arcave/reference/limitations/).

### Since alpha.7

**Breaking changes**

- **The default session is named `default`, not `baseline`, and is an ordinary session.** It has an id and a record of its own, made by the first `savepoint create` in it. Until then `savepoint list` and `session list` show nothing for it, `down` still works, and every other command naming it is refused. `session remove --force default` deletes it whole; the next `savepoint create` makes it anew. An alpha's `baseline` has no record, so it is not a session any more: only `session list --all` shows it. See [Sessions](https://www.greenmask.io/docs/arcave/concepts/sessions/).
- **One provider flag.** `--compose-progress` is `--provider-progress`; `--wait-timeout` and `--stop-timeout` are gone, and `compose.wait_timeout` and `compose.stop_timeout` are set in the config file or through `ARCAVE_COMPOSE_*`. See [Flags](https://www.greenmask.io/docs/arcave/providers/compose/configuration/#flags).
- **A custom restic `image` needs `/bin/sh`, `cat` and `sleep` under every transport**, and `mkfifo` under `stdio` as before. The stock image has them. See [`backends.cdc`](https://www.greenmask.io/docs/arcave/providers/compose/configuration/#backendscdc).

**New**

- **The post-quantum age keys `age-keygen` makes by default** (`AGE-SECRET-KEY-PQ-1…`) are accepted beside X25519 ones. A store keeps the key it was first written with: an X25519 store opens with its key, and a post-quantum key for it is refused. A post-quantum key adds about 1.6 KiB to every stored object. See [`encryption`](https://www.greenmask.io/docs/arcave/reference/configuration/#encryption).
- **`status` warns `head-session-gone`** when the head marker names a session the store does not hold, as after the store was made anew; the next savepoint then records no parent. See [What the warnings say](https://www.greenmask.io/docs/arcave/reference/cli/status/#what-the-warnings-say).

**Fixed**

- **A killed arcave leaves no container of its own.** The one-shot containers that move volume data stop and are removed by the daemon once the arcave that ran them is gone, so they no longer hold up `arcave down` or `docker compose down -v`. See [Interrupted rollback](https://www.greenmask.io/docs/arcave/reference/interrupted_rollback/).
- **No false warnings after a rollback rebuilt a multi-replica service**: a savepoint no longer warns that replicas run on another image than compose created them from, nor, on Podman, that they differ in networks.
- **The text log is colored only on a terminal**: a log written to a file carries no color.

### Thanks

To everyone who ran the alphas and told us where they broke. Tell us what you build with it: [Discord](https://discord.com/invite/rKBKvDECfd), [Issues](https://github.com/GreenmaskIO/arcave/issues), [Documentation](https://www.greenmask.io/docs/arcave/).

## v0.1.0-alpha.7 — 2026-12-06

Two checkouts, sessions or stores working on one compose project no longer run over each other: arcave locks the compose project on its daemon and keeps its interrupted-rollback marker there. A savepoint records the savepoint it was taken over and the runtime it was taken on, and a rollback goes through over a rebuilt image.

> [!WARNING]
> **This is still an alpha.** Commands, flags, output, config keys and the storage format may change between alpha releases with no migration path. Savepoints taken with alpha.6 may not be readable by alpha.7: such a record is skipped with a warning, and `arcave gc` collects it. Do not use it in production yet.

### Breaking changes

- **The interrupted-rollback marker lives on the daemon, not in `.arcave/inflight.json`.** It is an empty volume, `arcave-inflight-<compose project>-<uuid>`, mounted nowhere, the marker in its `io.arcave.inflight.*` labels; a rollback that finishes leaves nothing behind. There is one per daemon and arcave project: every checkout and machine with the same `project.name` sees it against that daemon, and `status` reads `rollback-pending` there; deleting `.arcave/` no longer erases it. Another daemon or Podman user has its own. A `.arcave/inflight.json` left by an earlier version is not read: delete it by hand. To remove the marker yourself, `docker volume ls --filter label=io.arcave.inflight.compose-project=<name>`, then `docker volume rm`. See [the inflight marker](https://www.greenmask.io/docs/arcave/internals/guarantees/#the-interrupted-rollback-marker).
- **`gc`, `savepoint remove` and `session remove` no longer read the marker** and are never refused by it; they still run without a daemon. The way back from an interrupted rollback — its safety snapshot, the newest of its compose project, which `retain_recent: 1` keeps — can therefore be deleted; the marker then refuses a rollback to any other savepoint, and `arcave down --force` followed by `arcave up <savepoint>` gets out. See [Troubleshooting](https://www.greenmask.io/docs/arcave/reference/interrupted_rollback/#the-way-back-from-an-interrupted-rollback-is-gone).
- **gc's result has no `warnings`**: a standing rollback is `status`'s to show.
- **`arcave status --format json` moves the compose project's services under `detail`.** `services` is `detail.services`, `deployment.source` and `deployment.replaced` are `detail.source` and `detail.replaced`, and `deployment.savepoint.restored` is gone; `deployment` is `null` when no container carries a rollback's labels. `state` keeps its words. The same holds for the MCP `status` tool. See [arcave status](https://www.greenmask.io/docs/arcave/reference/cli/status/).
- **Text `status` says `absent`, not `not running`**, and no longer prints `N containers replaced since` or `restored N volumes, M layers`: each recreated replica has its `replica-recreated` warning, and `savepoint list` shows what a savepoint holds.
- **A savepoint's `summary` has no `gaps` and no `replicas`.** What a rollback does not put back is in `detail.not_covered` and in a status of its deployment; the layers it holds in `detail.writable_layers`.
- **`down`'s `deployment` has no `service_replicas`.**
- **A failure's details and the way out are in the error, not the log.** A revert, restart or cleanup that failed after the first error, and the command that recovers an interrupted rollback, are part of the error's text, so the MCP tools return them too; the CLI names the fix in flags, the MCP tools in their arguments. Nothing of it is logged beside the error any more.

### New

- **A compose project is locked on its daemon.** `savepoint create`, `rollback`, `up` and `down` take the lock after the session's, and `arcave gc` for each compose project whose restored layer tags it removes, which closes the window where gc could remove a tag a rollback was about to use. The lock is an empty volume, `arcave-lock-<compose project>-<claim>`, renewed every 5 seconds and taken over once 30 seconds stale. A command that finds it held waits up to 60 seconds, shown as the `compose.lock` progress step, then fails naming the holder. See [One compose project at a time on its daemon](https://www.greenmask.io/docs/arcave/internals/guarantees/#one-compose-project-at-a-time-on-its-daemon) and [Troubleshooting](https://www.greenmask.io/docs/arcave/reference/troubleshooting/#compose-project-locked-on-the-daemon).
- **A savepoint records its `parent`**: the savepoint the environment stood at when it was taken. A head marker on the daemon, an empty volume `arcave-head-<compose project>-<uuid>`, names it; `savepoint create`, a rollback, `up` and a revert write it, `down` clears it. `arcave status` shows it as `head`, beside the `deployment` the containers were built from. The marker never fails a command: one that cannot be written is a notice, and the next savepoint is recorded without a parent. See [The head marker](https://www.greenmask.io/docs/arcave/providers/compose/internals/#the-head-marker).
- **A savepoint records the runtime it was taken on**, in `detail.runtime`. A rollback or `up` onto another — Docker Desktop, Docker Engine or Podman — warns before anything stops and adds a `runtime-changed` notice, then goes ahead. A version upgrade does not warn. See [output](https://www.greenmask.io/docs/arcave/providers/compose/output/).
- **A rollback names the volumes it keeps.** A named volume added since the savepoint still stays with its data; each is now named in a `volume-undeclared` notice. See [A volume added since the savepoint stays](https://www.greenmask.io/docs/arcave/providers/compose/rollback_and_deployment/#a-volume-added-since-the-savepoint-stays).
- **Every network and named volume a rollback, `up` or revert creates carries `io.arcave.origin.*` labels** naming the build that created it: arcave project, session, savepoint and `created-at`. See [A deployment lives in the daemon](https://www.greenmask.io/docs/arcave/providers/compose/rollback_and_deployment/#a-deployment-lives-in-the-daemon).
- **`session remove`'s result has `notices`** when the current session it removed is still named by `.arcave/current_session`; run `arcave session unset`.

### Changed

- **arcave's labels no longer count toward compose's `config-hash`.** A `docker compose up` after a rollback still recreates every container it built, because the spec carries image and engine defaults; see [the limitation](https://www.greenmask.io/docs/arcave/providers/compose/rollback_and_deployment/#docker-compose-up-recreates-every-container-a-rollback-built).
- **The storages library's log reaches arcave's**: close, remove and abort failures it swallows, Azure's server-side-copy fallback and the s3 debug output, at arcave's log level and format, tagged `source=slog`.
- **The docs are laid out by what you want to do**: concepts, five use cases with real command output, reference, and a runnable directory per use case under `examples/`. Every page moved.
- **Go 1.27.4.**
- **Dependencies:** docker compose 5.8.1, `compose-go` 2.17.0, `docker/cli` 29.10.1, the MCP `go-sdk` 1.9.0, `bubbletea` 2.2.0, `aws-sdk-go-v2` 1.48.1 with `service/s3` 1.116.1, `klauspost/compress` 1.20.5 and `labstack/echo` 4.16.6. The quickstart example's app: `pgx` 5.9.2, `golang.org/x/crypto` 0.52.0 and `golang.org/x/net` 0.54.0.

### Fixes

- `rollback` and `savepoint create` no longer refuse with `No such image` after `docker build` moved a service's tag while its container still runs on the old build. The old build is loaded back from the store when an earlier savepoint of the session holds it; otherwise the container's writable layer is left out, listed in `not_covered.writable_layers` with the reason `image_gone`, and warned of. See [A service you rebuild](https://www.greenmask.io/docs/arcave/providers/compose/what_a_savepoint_holds/#a-service-you-rebuild).
- A rollback builds each network as your compose file declared it, so the `docker compose up` you run afterwards no longer recreates it, and keeps as it stands a network another compose project's containers are on.
- A savepoint record this arcave cannot read, one an earlier version wrote, is skipped with a warning instead of refusing `savepoint create`, `list`, `rollback`, `remove` and `gc` for the whole session; `arcave gc` collects its tree.
- An interrupt during a rollback's first marker write no longer leaves a `recreating` marker that refused every later command on an untouched compose project.

### Good to know before you rely on it

- `docker volume prune -a`, `podman volume prune -a` and `podman system prune --volumes` delete arcave's volumes on the daemon: the inflight marker's, and arcave forgets the rollback was interrupted; a held lock's, and its command stops before its next destructive step; the head marker's, and the next savepoint has no parent. A plain `volume prune` keeps them. Don't prune volumes while arcave runs on the daemon.
- A bind mount's directory is shared by every daemon of the machine: a rollback interrupted while writing into it under one daemon or Podman user is not marked under another.
- An arcave older than alpha.7 neither takes the daemon's lock nor moves the head marker. Run one arcave version against a daemon.
- A savepoint taken while a container runs on a build no savepoint stored holds no writable layer of it, and records the old build's `ENV`, `CMD` and `ENTRYPOINT` as declared. Take a savepoint before you rebuild.
- The labels a rollback puts on its containers, networks and volumes are plain text in the Docker daemon, the session's and the savepoint's names included, under `encryption.enabled` too: anyone who can `docker inspect` them reads them.
- On Podman, a rollback does not put back what Podman does not store: `sysctls`, a fixed `ipv4_address`, `domainname`, a network's IPAM options and a few more. A project with `links:` does not run on Podman at all.
- A savepoint taken on Docker is not meant to be rolled back on Podman, or the other way round. arcave warns before the stop, and such a rollback can still fail after the project has stopped.
- gc does not read the interrupted-rollback marker, and may delete the safety snapshot its recovery needs. Recover first.
- **Lose the encryption key and the store is lost.** There is no recovery key.
- The services stop during every rollback, and during a savepoint unless their capture mode is `pause` or `live`, for longer when the volumes are large.
- After a rollback, running `docker compose up` by hand recreates the containers from your compose file, and the restored container files are lost. Volume data stays. `arcave status` names the containers recreated that way.
- On a store shared by several machines, run `arcave gc` without `--dry-run` only while no other machine works in the same session. In rare cases two machines claiming the store lock at the same moment both believe they hold it, and gc could then delete data another machine's savepoint has just reused.
- SFTP storage does not check the server's host key yet.

The full list is in [Limitations](https://www.greenmask.io/docs/arcave/reference/limitations/).

### Links

- [Documentation](https://www.greenmask.io/docs/arcave/)
- [Discord](https://discord.com/invite/rKBKvDECfd)
- [Issues](https://github.com/GreenmaskIO/arcave/issues)

## v0.1.0-alpha.6 — 2026-11-18

Take a savepoint without restarting a service, prepare the application for it with hooks, and end an environment or bring it back from a savepoint with `arcave down` and `arcave up`.

> [!WARNING]
> **This is still an alpha.** Commands, flags, output, config keys and the storage format may change between alpha releases with no migration path. Savepoints taken with alpha.5 may not be readable by alpha.6. Do not use it in production yet.

### Breaking changes

- **`arcave tools generate-compose` is gone, and so is the MCP `compose_generate` tool.** `arcave tools` no longer exists, and `arcave mcp` serves fifteen tools.
- **`rollback.leftover_volumes` is `compose.leftover_volumes`**, and its variable `ARCAVE_COMPOSE_LEFTOVER_VOLUMES`. A config that still sets the old key is refused: `'rollback' has invalid keys: leftover_volumes`. The values and what they do are the same. See [compose](https://www.greenmask.io/docs/arcave/providers/compose/configuration/#compose).
- **A savepoint that committed but did not come back fails with `savepoint <id> committed; bringing the project back: …`**, not `…; services failed to start: …`. Under it, `starting services: …` is the restart, `post-capture hook of <replica> failed: …` a hook. The savepoint exists and is complete, as before.
- **A capture failure is prefixed `capturing the savepoint:`**, not `capturing volumes:`.
- **`--progress json`: a savepoint's stop and start are `savepoint.hold` and `savepoint.release`**, steps of type `workflow`, with `compose.stop` and `compose.start` under them. Only the kinds a workflow opens itself — the roots, `session.lock`, `rollback.prepare` and its siblings, `savepoint.drop`, `session.copy`, `gc.find`, `gc.retain`, `gc.erase` — are the stream's contract now; the ones under them that read and change the compose project are shown as they are and may change. See [step kinds](https://www.greenmask.io/docs/arcave/reference/output/#step-kinds).

### New

- **Capture modes: a savepoint without a restart.** `arcave.capture.mode` on a service, or `capture.mode` for every service no label names, picks how it is held still while its volumes are copied: `stop` (the default, consistent), `pause` (frozen with `docker pause` and resumed after, crash-consistent — clients keep their connections) or `live` (left running; consistency is yours). A savepoint resumes every replica it finds frozen, yours included, with a warning, and leaves the project running. A rollback, its safety snapshot included, always stops. See [Capture modes](https://www.greenmask.io/docs/arcave/providers/compose/capture_modes/).
- **Capture hooks.** `arcave.hook.pre-capture` runs a command in every running replica of a service before it is held, `arcave.hook.post-capture` once the project is back — a `CHECKPOINT`, `redis-cli SAVE`, a maintenance switch, a lock. `.user`, `.timeout` and `.on-error` tune each one; `capture.hooks.timeout` (60s) and `capture.hooks.on_error` (`fail`) are the defaults. A failed `pre-capture` hook fails the savepoint before anything is held; one let through by `on-error: continue` is recorded in the savepoint's `not_covered.failed_hooks`. A rollback runs no hook. See [Hooks](https://www.greenmask.io/docs/arcave/providers/compose/hooks/#preparing-the-application).
- **`arcave up` and `arcave down`.** `down` ends the environment on the daemon — containers, networks, the volumes it owns, its containers' anonymous volumes and its restored layer tags — once every replica's deployment labels name this session; bind mounts and external volumes stay, and it takes no savepoint. `up [savepoint]` builds the compose project from a savepoint, the newest by default, and is refused while the daemon holds anything of it. `--force` takes down an environment someone else deployed and clears this compose project's interrupted-rollback marker on `down`, and drops everything of the compose project first, with no backup, on `up`. See [arcave up](https://www.greenmask.io/docs/arcave/reference/cli/up/) and [arcave down](https://www.greenmask.io/docs/arcave/reference/cli/down/).
- **The `up` and `down` MCP tools**, with the arguments of the commands and the same refusals, their hints in the tools' own terms. Both are marked destructive.

### Changed

- **gc deletes retired safety snapshots last.** It picks the ones past `gc.safety_snapshots.retain_recent` in a new `gc.retain` step, after every collector has looked, and deletes them after every compose project's other kinds. Shared data only a retired one used is collected by the next run. See [arcave gc](https://www.greenmask.io/docs/arcave/reference/cli/gc/).
- **Under the hood, arcave now runs its workflows over a provider contract**, with docker compose as the one provider behind it. Savepoint records and command results are unchanged.
- **`github.com/greenmaskio/storages` 0.5.1**, with the AWS SDK of the `s3` storage at `aws-sdk-go-v2` 1.48.0 and `service/s3` 1.114.10.
- **Dependencies:** docker compose 5.7.1, `docker/cli` 29.10.0, `moby/moby/api` 1.57.0 and `moby/moby/client` 0.6.3, `lipgloss` 2.1.1, `klauspost/compress` 1.20.4, `labstack/echo` 4.16.5 and the OpenTelemetry SDK 1.47.0.

### Fixes

- A rollback's safety snapshot keeps its warning about ignored capture labels when its plan fails.
- A rollback whose target savepoint record cannot be read says so, instead of reporting an invalid capture policy.

### Good to know before you rely on it

- A `pause` savepoint is crash-consistent, not clean: the database replays its journal on the next start. Everything it needs to recover — for Postgres `pg_wal` too, if it lives on its own volume — must be in volumes the savepoint captures.
- Podman rootless on cgroup v1 cannot pause: a `pause` savepoint fails there before anything is captured, and the project is started back.
- A hook that times out, or whose savepoint is interrupted, is not killed: the Docker API cannot stop an exec, so it runs on in the container and may finish after the `post-capture` hook that undoes it. Make `post-capture` idempotent.
- Compose's own `pre_stop` and `post_start` hooks are not run by arcave.
- The labels a rollback puts on its containers are plain text in the Docker daemon, the session's and the savepoint's names included, under `encryption.enabled` too: anyone who can `docker inspect` the containers reads them.
- `status` on another machine, or against another daemon, does not see a rollback interrupted on this one: `.arcave/inflight.json` is local, so it reads `absent` or `degraded` there, not `rollback-pending`.
- On Podman, a rollback does not put back what Podman does not store: `sysctls`, a fixed `ipv4_address`, `domainname`, a network's IPAM options and a few more. A project with `links:` does not run on Podman at all.
- A savepoint taken on Docker is not meant to be rolled back on Podman, or the other way round. arcave checks nothing, and such a rollback can fail after the project has stopped.
- A gc on another machine sharing the store doesn't see a rollback interrupted on this one, and may delete the safety snapshot its recovery needs. Recover first.
- **Lose the encryption key and the store is lost.** There is no recovery key.
- The services stop during every rollback, and during a savepoint unless their capture mode is `pause` or `live`, for longer when the volumes are large.
- After a rollback, running `docker compose up` by hand recreates the containers from your compose file, and the restored container files are lost. Volume data stays. `arcave status` names the containers recreated that way.
- On a store shared by several machines, run `arcave gc` without `--dry-run` only while no other machine works in the same session. In rare cases two machines claiming the store lock at the same moment both believe they hold it, and gc could then delete data another machine's savepoint has just reused.
- SFTP storage does not check the server's host key yet.

The full list is in [Limitations](https://www.greenmask.io/docs/arcave/reference/limitations/).

### Links

- [Documentation](https://www.greenmask.io/docs/arcave/)
- [Discord](https://discord.com/invite/rKBKvDECfd)
- [Issues](https://github.com/GreenmaskIO/arcave/issues)

## v0.1.0-alpha.5 — 2026-11-11

See what a compose project runs and which savepoint a rollback put there, look into one session, and name a safety snapshot by the rollback it was taken before.

> [!WARNING]
> **This is still an alpha.** Commands, flags, output, config keys and the storage format may change between alpha releases with no migration path. Savepoints taken with alpha.4 may not be readable by alpha.5. Do not use it in production yet.

### Breaking changes

- **`arcave rollback --no-safety-snapshot` replaces `--safety-snapshot=false`.** Both flags are plain switches now and take no value: `--safety-snapshot` takes a safety snapshot even under `rollback.safety_snapshot: false`, `--no-safety-snapshot` takes none, and the two cannot be passed together. Without either, the config decides.
- **`ARCAVE_COMPOSE_PROJECT_NAME` names the compose project.** `ARCAVE_PROJECT_NAME` no longer does: it is only the config key `project.name`, the storage tenant, as every `ARCAVE_<KEY>` is. A shell that exports it keeps its tenant and now has to name the compose project with `-p` or the new variable.
- **The MCP tools' `project` argument is `compose_project`.**
- **`savepoint remove --retain-recent 0` deletes every savepoint** of the compose project in the session the command works in, and so does `retain_recent: 0` in the MCP `savepoint_remove` tool, which now takes `null` too. Both used to be refused as no selector. Safety snapshots are untouched. Omitting the flag or the field, or sending `null`, still means no recency rule.
- **`session list` names the current session by `current_source`, not `current`.** The JSON field `current: true|false` is gone; the current session carries `current_source`, which says where it was named — `{"source": "flag"}`, `"env"`, `"pointer"` or `"default"` — and is absent on every other. The same holds for the MCP `session_list` tool. Each entry also gains `safety_snapshot_count`, and the terminal table a `COMPOSE PROJECTS` column, its `STATUS` column shown only under `--all`.
- **`savepoint remove` refuses `--retain-recent 0` beside an id or name, and a negative `--retain-for`.** `0` with ids was silently ignored and is now a selector conflict, as any other retention rule there is; the same holds for `retain_recent: 0` with `refs` in the MCP `savepoint_remove` tool. `--retain-for -1h` (and `retain_for: "-1h"`) used to delete everything and is now refused with `retain-for must be zero or positive`.
- **`--format auto` prints text whenever stdout is a terminal.** Before, it printed text only while the live tree was drawn, so `--progress log`, `--log-format json` or a redirected stderr turned the result into JSON on a terminal. A pipe or a file still gets JSON; `--format json` or `ARCAVE_FORMAT=json` asks for it on a terminal. `arcave tools generate-compose` now has a text summary there too.
- **A safety snapshot has no name; `taken_before_rollback_to` says which rollback it was taken before.** It was named `safety-snapshot-<id of the rollback's target>`, which read as the target and selected nothing. Now its `name` is `""` in every record (`savepoint list`, `session show`, `rolled_back_to`, `removed`, the MCP tools), and the new `taken_before_rollback_to: {"id", "name"}` names that rollback's target as it was named then. In `status` JSON, `deployment.savepoint.name` is absent for a safety snapshot, and the container label `io.arcave.deployment.savepoint-name` is `""`. On a terminal a safety snapshot lists as `before rollback to <target> (safety)`, and rolling back to one prints `Rolled back to the state before rollback to <target> · <id> · <time>`.

### New

- **`arcave status`.** `arcave status -p <compose-project>` shows what the Docker daemon runs for a compose project: the savepoint a rollback deployed, from which session and when, each replica's state, health and ports, the containers recreated outside arcave since, and a rollback in progress or interrupted. It takes no lock and writes nothing. Every rollback now labels the containers it builds with `io.arcave.deployment.*`, which `status` reads, so it answers even after the savepoint is removed; the store only adds the savepoint's record, and a store it cannot read leaves the result partial (exit `1`), not failed. Every warning carries a stable code, explained in [`arcave status`](https://www.greenmask.io/docs/arcave/reference/cli/status/#what-the-warnings-say). The MCP server serves it as the `status` tool.
- **`arcave session show [<session>]`.** One session's savepoints, every compose project's at once and newest first, safety snapshots among them and counted apart, and the session it was forked from by id and current name. It reads the store alone: no daemon, no lock, no `-p`. `latest` names the newest session, `current` the one a command works in; both work in `session create --from` too. `session list`, `show` and `current` say where the current session was named — `--session`, `ARCAVE_SESSION`, `session set`, or the default — and which session an override hides. The MCP server serves it as the `session_show` tool.
- **A rollback names the leftover volumes it overwrote.** Rolling back a compose project taken down overwrites the named volumes `compose down` kept, and no safety snapshot holds what they held. The result now lists them in `leftover_volumes` and warns of each, first and severe, on the terminal, in JSON and in the MCP tool.

### Changed

- **`savepoint create` no longer compares its capture with the latest savepoint's.** It warned when a unit's capture changed since then; what a savepoint does not hold is in its `not_covered`, as before, and the capture no longer reads the previous savepoint's spec from the store.
- **Turning encryption on over an arcave project that holds data is refused** by every command, reading or writing, and leaves the project as it was. Before, the first command marked it encrypted and what it held became unreadable. Start an encrypted store at an empty location, or move savepoints across [by hand](https://www.greenmask.io/docs/arcave/reference/troubleshooting/#turning-encryption-on-for-a-project-with-data).
- **`github.com/greenmaskio/storages` 0.5.0**, with `golang.org/x/crypto` 0.59.0 and `golang.org/x/net` 0.62.0: seven published advisories in the SSH and HTTP/2 code the SFTP and Azure storage reach. `pkg/sftp` 1.13.12 rejects malformed server replies.

### Fixes

- A rollback, its revert and `savepoint create` no longer fail on a compose project whose one-shot service — a migration, a seed — exits `0` while no other service waits on it with `service_completed_successfully`. arcave now waits for the start itself: an exit `0` is ready, any other exit fails.
- Under `encryption.enabled`, a command that writes nothing — `savepoint list`, `session list` — no longer marks the store encrypted, and the new `status` never does. Before, any command did, and every host without the key was then refused until `encryption.json` was deleted by hand.
- On Docker Desktop, a bind mount is recorded with its host path again. Its VM path (`/host_mnt/…`) reached the savepoint's spec, `tools generate-compose` and a replica a rollback rebuilt whenever another mount came before it.
- `arcave rollback` to an id or a name no savepoint carries says so right away, instead of after waiting for the session lock.
- The savepoint create and rollback titles print the full savepoint id. The first eight characters were the same for savepoints taken within about a minute and no selector accepted them.
- A failure to open a command's dependencies is no longer wrapped in `init dependencies:`; the failed step names itself.
- gc's `FREED` total prints the known part with a `+` when some deletion freed an unknown amount, as `SIZE` does, instead of `?`.

### Good to know before you rely on it

- The labels a rollback puts on its containers are plain text in the Docker daemon, the session's and the savepoint's names included, under `encryption.enabled` too: anyone who can `docker inspect` the containers reads them.
- `status` on another machine, or against another daemon, does not see a rollback interrupted on this one: `.arcave/inflight.json` is local, so it reads `absent` or `degraded` there, not `rollback-pending`.
- On Podman, a rollback does not put back what Podman does not store: `sysctls`, a fixed `ipv4_address`, `domainname` and a few more. A project with `links:` does not run on Podman at all.
- A savepoint taken on Docker is not meant to be rolled back on Podman, or the other way round. arcave checks nothing, and such a rollback can fail after the project has stopped.
- A gc on another machine sharing the store doesn't see a rollback interrupted on this one, and may delete the safety snapshot its recovery needs. Recover first.
- **Lose the encryption key and the store is lost.** There is no recovery key.
- The services stop during every savepoint and rollback, for longer when the volumes are large.
- After a rollback, running `docker compose up` by hand recreates the containers from your compose file, and the restored container files are lost. Volume data stays. `arcave status` names the containers recreated that way.
- On a store shared by several machines, run `arcave gc` without `--dry-run` only while no other machine works in the same session. In rare cases two machines claiming the store lock at the same moment both believe they hold it, and gc could then delete data another machine's savepoint has just reused.
- SFTP storage does not check the server's host key yet.

The full list is in [Limitations](https://www.greenmask.io/docs/arcave/reference/limitations/).

### Links

- [Documentation](https://www.greenmask.io/docs/arcave/)
- [Discord](https://discord.com/invite/rKBKvDECfd)
- [Issues](https://github.com/GreenmaskIO/arcave/issues)

## v0.1.0-alpha.4 — 2026-11-08

Run arcave on Podman, undo a rollback, and skip the safety snapshot when a rollback has to be fast. arcave now drives compose 5.7.

> [!WARNING]
> **This is still an alpha.** Commands, flags, output, config keys and the storage format may change between alpha releases with no migration path. Savepoints taken with alpha.3 may not be readable by alpha.4. Do not use it in production yet.

### Breaking changes

- **A rollback keeps its safety snapshot.** Before, a rollback that succeeded deleted it. Now it is the rollback's undo: `arcave rollback <id>`, with the id the result names in `safety_snapshot` (was `safety_snapshot_kept`), puts back the state the rollback replaced. Safety snapshots pile up until you run `arcave gc`, which keeps the newest `gc.safety_snapshots.retain_recent` of each compose project, 1 by default, and deletes the rest; `--kind safety-snapshots` narrows a run to them. On `fullcopy` each one is a full copy of the volumes, so run gc after a rollback or on a schedule. `--progress json` no longer reports a `volume.remove` step.
- **gc removes an unused `arcave/…` layer tag right away.** The one-hour grace is gone, and with it `gc.restored_layer_grace`, `--restored-layer-grace` and the MCP `gc` argument `restored_layer_grace`. A config that still sets the key is refused.
- **`docker.tls_verify` is gone.** Any of `docker.cert_path`, `ca_file`, `cert_file` or `key_file` turns TLS on and verifies the daemon's certificate; `docker.skip_tls_verify` turns it on without verifying. A config that still sets `tls_verify` is refused.

### New

- **Podman.** Rootless and rootful Podman, local or behind TLS: volumes, container files and images are all captured and put back. arcave does not read `CONTAINER_HOST`, so point `DOCKER_HOST` at Podman's socket, as [Connecting to Podman](https://www.greenmask.io/docs/arcave/providers/compose/requirements/#connecting-to-podman) shows.
- **Roll back without a safety snapshot.** `arcave rollback --safety-snapshot=false`, `rollback.safety_snapshot: false` in the config or `safety_snapshot: false` in the MCP `rollback` tool skips capturing the live project. It is faster, most of all on large volumes, but nothing can undo the rollback, and after a failure the project stays as it is until you run a rollback again.

### Changed

- **compose 5.7** (was 2.40), reached through the moby client.
- **Dependencies are past 24 published security advisories.** Eleven went with `github.com/docker/docker`, `compose/v2` and the older docker/cli, buildkit, go-archive and distribution; the rest with updates of echo, containerd, klauspost/compress, grpc, moby/sys/user and the OpenTelemetry exporter.

### Fixes

- A rollback no longer recreates a named volume it does not restore. When a volume's driver, options or labels changed since the savepoint, compose asks before recreating it, and arcave said yes to every volume, so the data of one it does not capture was lost. Now such a volume keeps its settings and data, and the rollback warns with its name.
- The container of a compose `pre_start` hook or of a provider is no longer taken for a replica of its service.
- `DOCKER_TLS_VERIFY` and `DOCKER_CERT_PATH` now apply beside a `tcp://` `DOCKER_HOST`. Before, arcave ignored them.
- `savepoint list` and `savepoint remove` no longer contact the daemon under `backends.cdc.transport: tcp` either.

### Good to know before you rely on it

- On Podman, a rollback does not put back what Podman does not store: `sysctls`, a fixed `ipv4_address`, `domainname` and a few more. A project with `links:` does not run on Podman at all.
- A savepoint taken on Docker is not meant to be rolled back on Podman, or the other way round. arcave checks nothing, and such a rollback can fail after the project has stopped.
- A gc on another machine sharing the store doesn't see a rollback interrupted on this one, and may delete the safety snapshot its recovery needs. Recover first.
- **Lose the encryption key and the store is lost.** There is no recovery key.
- The services stop during every savepoint and rollback, for longer when the volumes are large.
- After a rollback, running `docker compose up` by hand recreates the containers from your compose file, and the restored container files are lost. Volume data stays. compose 5.7 does not change that.
- On a store shared by several machines, run `arcave gc` without `--dry-run` only while no other machine works in the same session. In rare cases two machines claiming the store lock at the same moment both believe they hold it, and gc could then delete data another machine's savepoint has just reused.
- SFTP storage does not check the server's host key yet.

The full list is in [Limitations](https://www.greenmask.io/docs/arcave/reference/limitations/).

### Links

- [Documentation](https://www.greenmask.io/docs/arcave/)
- [Discord](https://discord.com/invite/rKBKvDECfd)
- [Issues](https://github.com/GreenmaskIO/arcave/issues)

## v0.1.0-alpha.3 — 2026-11-05

Encrypt the store on your own machine, run `cdc` without opening a port, and store smaller `fullcopy` savepoints by default.

> [!WARNING]
> **This is still an alpha.** Commands, flags, output, config keys and the storage format may change between alpha releases with no migration path. Savepoints taken with alpha.2 may not be readable by alpha.3. Do not use it in production yet.

### Breaking changes

- **`cdc` now reaches its repositories over `docker exec` by default.** The new key `backends.cdc.transport` is `stdio` unless you set it, so existing configs switch: no port opens, and a remote `DOCKER_HOST` works. It is usually slower than before: on Docker Desktop a full restore of 1 GiB took 7.2 s against 1.8 s. To go back, set `transport: tcp`. Under `stdio`, `server_address`, `server_scheme`, `container_host` and `network_mode` are ignored with a warning, and a custom `backends.cdc.image` must ship `/bin/sh`, `mkfifo` and `cat`.
- **Every config key now reads its `ARCAVE_<KEY>` variable.** Before, a variable only worked for a key the file already carried or a flag bound. Now `ARCAVE_BACKENDS_CDC_RESTORE_MODE=wipe` works with no `backends` section in the file. A stale variable you still have exported can now change what a command does, and an invalid one fails it. `arcave init` still reads none of them into the file it writes.
- **`fullcopy` compresses volume archives with zstd by default.** Each one is stored as `data.tar.zst` instead of `data.tar`, and its `stats` entry gains `"payload": {"compression": "zstd"}`. `size_bytes` is still the uncompressed tar, and `stored_bytes` is what reached the store. Anything that reads archives straight from the store needs to decompress them, or set `backends.fullcopy.compression: none`.

### New

- **Encrypt the store.** With `encryption.enabled: true`, every object arcave stores is encrypted on your machine to an [age](https://age-encryption.org) key: records, compose specs, volume data, container files, images, `cdc` repositories and session locks. arcave keeps no copy of the key. The store holds only its public half, so a host with no key or the wrong one is refused before anything stops.

  ```shell
  age-keygen                                      # prints AGE-SECRET-KEY-1…
  export ARCAVE_ENCRYPTION_KEY=AGE-SECRET-KEY-1…
  ```

  ```yaml
  # .arcave/config.yaml
  encryption:
    enabled: true
  ```

  Start an encrypted store at an empty location: arcave encrypts nothing in place, and switching it on over existing data leaves that data unreadable.

- **Smaller `fullcopy` savepoints.** A fresh `postgres:16` volume went from 40.8 MB to about 2.5 MB. A rollback reads each archive's format from its savepoint, so changing `backends.fullcopy.compression` only affects new savepoints.

### Fixes

- `savepoint list` and `savepoint remove` no longer contact Docker under the default `stdio` transport, whichever `snapshot.backend` you use, so they work while the daemon is down. Under `backends.cdc.transport: tcp` with `network_mode: auto` they still do.

### Good to know before you rely on it

- **Lose the encryption key and the store is lost.** There is no recovery key.
- Encryption hides contents, not names and sizes: savepoint ids, volume names and compose project names stay readable in the store. Anyone who can write to the store can still delete objects. Volumes and images in Docker on the host stay unencrypted.
- **Podman is not supported yet.** arcave lets it through with a warning, and a default `savepoint create` fails there. Don't get past that by turning off `capture.writable_layers` and `capture.images`: a `fullcopy` rollback then brings volumes back empty while reporting success, and with either backend a rollback to a savepoint taken after an earlier rollback fails, removes the project's containers and leaves an `inconsistent` marker that refuses further commands.
- The services stop during every savepoint and rollback, for longer when the volumes are large.
- You can only go back to a savepoint you took. There is no point-in-time recovery.
- If you leave a service's container files out of savepoints, a rollback rebuilds it from its `image:`, which must still be in Docker or a registry. The image copy stored in the savepoint isn't used yet.
- Give every stateful service a health check. Without one, arcave treats a service as up as soon as its container starts.
- After a rollback, running `docker compose up` by hand recreates the containers from your compose file, and the restored container files are lost. Volume data stays.
- Some space takes two `arcave gc` runs to come back: an unused image's layers go on the run after the image.
- On a store shared by several machines, run `arcave gc` without `--dry-run` only while no other machine works in the same session. In rare cases two machines claiming the store lock at the same moment both believe they hold it, and gc could then delete data another machine's savepoint has just reused.
- gc leaves alone an `arcave/…` tag of a compose project no session holds any more, or one an earlier arcave version made. List them with `docker image ls --filter 'reference=arcave/*'` and remove those by hand.
- On Docker Desktop for macOS with VirtioFS file sharing, `cdc` can fail on bind mounts. Use named volumes, gRPC FUSE, or `fullcopy` for that project.
- SFTP storage does not check the server's host key yet.

The full list is in [Limitations](https://www.greenmask.io/docs/arcave/reference/limitations/).

### Links

- [Documentation](https://www.greenmask.io/docs/arcave/)
- [Discord](https://discord.com/invite/rKBKvDECfd)
- [Issues](https://github.com/GreenmaskIO/arcave/issues)

## v0.1.0-alpha.2 — 2026-10-31

Clean up after yourself with `arcave gc`, share one store between machines, and watch what each command is doing as it runs.

![arcave: savepoint, break, rollback](https://raw.githubusercontent.com/GreenmaskIO/arcave/main/docs/assets/demo/base-cycle.gif)

> [!WARNING]
> **This is still an alpha.** Commands, flags, output, config keys and the storage format may change between alpha releases with no migration path. Savepoints taken with alpha.1 may not be readable by alpha.2. Do not use it in production yet.

### Breaking changes

- **`session delete` is now `session remove`.** The MCP tool `session_delete` is now `session_remove`, and the JSON field `deleted` is now `removed`.
- **The MCP tool `savepoint_remove` takes `refs` instead of `ids`.** A ref is an id or a name.
- **The terminal shows a live progress tree and a text summary.** Before, every command printed JSON. Now a command run on a terminal (with `log.format: text`) draws its steps on stderr and prints its result as text. When stdout is a pipe or a file, the result is still JSON, so `ID=$(arcave savepoint create | jq -r .id)` keeps working. `--format json` asks for JSON on a terminal too.
- **`log.level` is empty by default.** Above the live tree only warnings are printed; with `--progress log` the default is `info`. Set `--log-level`, `ARCAVE_LOG_LEVEL` or `log.level` to choose.
- **Volume sizes moved in the savepoint record.** Each `stats` entry now carries `size_bytes`, `stored_bytes` and `reused_bytes` itself. They are no longer inside `payload`.
- **`savepoint remove` no longer deletes `cdc` data.** The restic snapshots of a removed savepoint stay until `arcave gc` forgets and prunes them.

### New

- **`arcave gc` gives back the space removed savepoints held.** It deletes savepoint directories no record names, stored images and layers no savepoint uses, the `cdc` snapshots of removed savepoints, and the `arcave/…` tags rollbacks left in Docker once no container uses them. `--dry-run` shows what would go and deletes nothing. It covers every compose project of the session, so it takes no `-p`. Agents get it as the MCP tool `gc`. New tags are kept for an hour, set by `gc.restored_layer_grace`.

  ```shell
  arcave savepoint remove --retain-recent 5
  arcave gc --dry-run
  arcave gc
  ```

- **Several machines can share one store.** Every command that changes a session now also locks it in the store, so two machines take turns instead of writing over each other. A command that finds the session busy waits up to 60 seconds, then fails naming the machine and the command that holds it. The lock of a crashed command is taken over after 30 seconds. If a rollback succeeds but can't drop its safety snapshot, the result names it in `safety_snapshot_kept`.
- **See progress as it happens.** `--progress tty` draws a live tree of the steps with bytes, rates and warnings. `--progress log` writes one log line per step. `--progress json` writes every step as a JSON line on stdout, with the result last. The default picks the tree on a terminal and the log elsewhere. `--format text|json` chooses how the result is printed. Both can also be set with `ARCAVE_PROGRESS` and `ARCAVE_FORMAT`.
- **Get a compose file back from a running project.** `arcave tools generate-compose -o recovered.yaml` writes a compose file from what Docker reports about the project. It is the same spec a savepoint records, for a project whose compose file was lost or never written. Agents get it as the MCP tool `compose_generate`.

  ```shell
  arcave tools generate-compose -p myapp -o recovered.yaml
  ```

- **Shorter commands.** `sp` and `save` for `savepoint`, `ls` for `list` and `rm` for `remove`:

  ```shell
  arcave sp ls
  arcave sp rm before-migration
  ```

### Fixes

- `savepoint remove` takes names as well as ids, as `rollback` does. Before, a name was reported as not found.
- `session remove baseline --force` empties the default session. It deletes all of its savepoints and keeps the session itself. Without `--force` it is refused, with a hint.

### Good to know before you rely on it

- The services stop during every savepoint and rollback, for longer when the volumes are large.
- You can only go back to a savepoint you took. There is no point-in-time recovery.
- If you leave a service's container files out of savepoints, a rollback rebuilds it from its `image:`, which must still be in Docker or a registry. The image copy stored in the savepoint isn't used yet.
- Give every stateful service a health check. Without one, arcave treats a service as up as soon as its container starts.
- After a rollback, running `docker compose up` by hand recreates the containers from your compose file, and the restored container files are lost. Volume data stays.
- Some space takes two `arcave gc` runs to come back: an unused image's layers go on the run after the image.
- On a store shared by several machines, run `arcave gc` without `--dry-run` only while no other machine works in the same session. In rare cases the store lock can't tell two machines apart, and gc could then delete data another machine's savepoint has just reused.
- gc leaves alone an `arcave/…` tag of a compose project no session holds any more, or one an earlier arcave version made. List them with `docker image ls --filter 'reference=arcave/*'` and remove those by hand.
- On Docker Desktop for macOS, `cdc` cannot capture bind mounts. Use named volumes, or `fullcopy` for that project.
- SFTP storage does not check the server's host key yet.

The full list is in [Limitations](https://www.greenmask.io/docs/arcave/reference/limitations/).

### Links

- [Documentation](https://www.greenmask.io/docs/arcave/)
- [Discord](https://discord.com/invite/rKBKvDECfd)
- [Issues](https://github.com/GreenmaskIO/arcave/issues)

## v0.1.0-alpha.1 — 2026-10-19

The first public release of arcave.

> [!WARNING]
> **This is an alpha.** Commands, flags, output, config keys and the storage format may change between alpha releases with no migration path, so a savepoint taken with one alpha may not be readable by the next. Do not use it in production yet.

### What arcave is

arcave saves the whole state of a running Docker Compose project and lets you come back to it in one command. A savepoint holds every volume, the files each container wrote, the images the services run on, and the compose setup itself. arcave reads the project from Docker, so it works with any compose project and needs no changes to your compose file.

### What you can do

- **Save the whole environment.** `arcave savepoint create <name>` captures databases, caches, object storage and container files in one go. The services are stopped briefly so the data is consistent.
- **Go back in one command.** `arcave rollback <name>`. If something fails halfway, arcave puts you back where you started. It also works after `docker compose down`.
- **Keep it tidy.** `savepoint list` shows the newest first. `savepoint remove` deletes savepoints by id or by age (`--retain-recent`, `--retain-for`), and `--dry-run` previews what would be deleted.
- **Branch your environment.** Sessions are separate lines of savepoints. Fork one with `session create --from`, switch with `session set`, and delete it when you're done.
- **Keep repeated savepoints cheap.** The `cdc` backend stores only what changed since the last savepoint. Container files are deduplicated with either backend.
- **Choose what is saved.** Use `arcave.*` labels in your compose file to leave out a cache directory or a whole service.
- **Store savepoints where you want.** A local folder (the default), S3-compatible storage, Azure Blob Storage, or SFTP.
- **Let agents use it.** `arcave mcp` gives AI agents savepoint, rollback and session tools. An agent can checkpoint before it acts and undo an attempt that failed.
- **Script it.** Every command prints JSON.

### Quick start

```shell
curl -fsSL https://greenmask.io/arcave/install.sh | bash

docker compose up -d
arcave init
export ARCAVE_PROJECT_NAME=myapp            # as `docker compose ls` names it

arcave savepoint create before-migration
# ...run the migration, the tests, the agent...
arcave rollback before-migration

arcave savepoint list
```

Try a change on its own branch, leaving the baseline untouched:

```shell
arcave session create --name feature-x --from baseline
arcave session set feature-x
```

Leave a cache directory out of every savepoint:

```yaml
services:
  app:
    labels:
      arcave.mounts.exclude: /app/cache
```

### Requirements

- Docker 25 or newer.
- Linux (amd64, arm64, armv6, armv7, ppc64le, riscv64, s390x) or macOS (Intel, Apple silicon). There is no Windows build.
- The `cdc` backend pulls and runs the `restic/restic` image.

### Good to know before you rely on it

- The services stop during every savepoint and rollback, for longer when the volumes are large.
- You can only go back to a savepoint you took. There is no point-in-time recovery.
- If you leave a service's container files out of savepoints, a rollback rebuilds it from its `image:`, which must still be in Docker or a registry. The image copy stored in the savepoint isn't used yet.
- Give every stateful service a health check. Without one, arcave treats a service as up as soon as its container starts.
- **There is no garbage collector yet, so in this alpha you clean up by hand:**
  - Removing a savepoint deletes its own data, but container data shared between savepoints and `cdc` chunks stay on disk. `arcave session delete` frees everything a session holds. `baseline` can't be deleted: once you no longer need any of its savepoints, delete its directory in the store by hand.
  - Every rollback leaves an `arcave/…` image tag in Docker. List them with `docker image ls --filter 'reference=arcave/*'` and remove the ones no running container uses.
- After a rollback, running `docker compose up` by hand recreates the containers from your compose file, and the restored container files are lost. Volume data stays.
- Don't point two machines at the same store. Only one command that changes something runs at a time, and that guard works within a single machine.
- On Docker Desktop for macOS, `cdc` cannot capture bind mounts. Use named volumes, or `fullcopy` for that project.
- SFTP storage does not check the server's host key yet.

The full list is in [Limitations](https://www.greenmask.io/docs/arcave/reference/limitations/).

### Links

- [Documentation](https://www.greenmask.io/docs/arcave/)
- [Discord](https://discord.com/invite/rKBKvDECfd)
- [Issues](https://github.com/GreenmaskIO/arcave/issues)
