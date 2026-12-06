---
title: arcave 0.1.0-alpha.7
description: The compose project locked on its daemon, the interrupted-rollback marker there too, a savepoint's parent and runtime, and rollback over a rebuilt image.
keywords: [arcave release notes, 0.1.0-alpha.7, changelog, compose project lock, head marker, savepoint parent, inflight marker, Open-Source, Greenmask]
---

# arcave 0.1.0-alpha.7

arcave 0.1.0-alpha.7 was released on 2026-12-06. Two checkouts, sessions or stores working on one compose project no longer run over each other: arcave locks the compose project on its daemon and keeps its interrupted-rollback marker there. A savepoint records the savepoint it was taken over and the runtime it was taken on, and a rollback goes through over a rebuilt image.

:::warning

**This is still an alpha.** Commands, flags, output, config keys and the storage format may change between alpha releases with no migration path. Savepoints taken with alpha.6 may not be readable by alpha.7: such a record is skipped with a warning, and `arcave gc` collects it. Do not use it in production yet.

:::

## Breaking changes

- **The interrupted-rollback marker lives on the daemon, not in `.arcave/inflight.json`.** It is an empty volume, `arcave-inflight-<compose project>-<uuid>`, mounted nowhere, the marker in its `io.arcave.inflight.*` labels; a rollback that finishes leaves nothing behind. There is one per daemon and arcave project: every checkout and machine with the same `project.name` sees it against that daemon, and `status` reads `rollback-pending` there; deleting `.arcave/` no longer erases it. Another daemon or Podman user has its own. A `.arcave/inflight.json` left by an earlier version is not read: delete it by hand. To remove the marker yourself, `docker volume ls --filter label=io.arcave.inflight.compose-project=<name>`, then `docker volume rm`. See [the inflight marker](../internals/guarantees.md#the-interrupted-rollback-marker).
- **`gc`, `savepoint remove` and `session remove` no longer read the marker** and are never refused by it; they still run without a daemon. The way back from an interrupted rollback — its safety snapshot, the newest of its compose project, which `retain_recent: 1` keeps — can therefore be deleted; the marker then refuses a rollback to any other savepoint, and `arcave down --force` followed by `arcave up <savepoint>` gets out. See [Troubleshooting](../reference/interrupted_rollback.md#the-way-back-from-an-interrupted-rollback-is-gone).
- **gc's result has no `warnings`**: a standing rollback is `status`'s to show.
- **`arcave status --format json` moves the compose project's services under `detail`.** `services` is `detail.services`, `deployment.source` and `deployment.replaced` are `detail.source` and `detail.replaced`, and `deployment.savepoint.restored` is gone; `deployment` is `null` when no container carries a rollback's labels. `state` keeps its words. The same holds for the MCP `status` tool. See [arcave status](../reference/cli/status.md).
- **Text `status` says `absent`, not `not running`**, and no longer prints `N containers replaced since` or `restored N volumes, M layers`: each recreated replica has its `replica-recreated` warning, and `savepoint list` shows what a savepoint holds.
- **A savepoint's `summary` has no `gaps` and no `replicas`.** What a rollback does not put back is in `detail.not_covered` and in a status of its deployment; the layers it holds in `detail.writable_layers`.
- **`down`'s `deployment` has no `service_replicas`.**
- **A failure's details and the way out are in the error, not the log.** A revert, restart or cleanup that failed after the first error, and the command that recovers an interrupted rollback, are part of the error's text, so the MCP tools return them too; the CLI names the fix in flags, the MCP tools in their arguments. Nothing of it is logged beside the error any more.

## New

- **A compose project is locked on its daemon.** `savepoint create`, `rollback`, `up` and `down` take the lock after the session's, and `arcave gc` for each compose project whose restored layer tags it removes, which closes the window where gc could remove a tag a rollback was about to use. The lock is an empty volume, `arcave-lock-<compose project>-<claim>`, renewed every 5 seconds and taken over once 30 seconds stale. A command that finds it held waits up to 60 seconds, shown as the `compose.lock` progress step, then fails naming the holder. See [One compose project at a time on its daemon](../internals/guarantees.md#one-compose-project-at-a-time-on-its-daemon) and [Troubleshooting](../reference/troubleshooting.md#compose-project-locked-on-the-daemon).
- **A savepoint records its `parent`**: the savepoint the environment stood at when it was taken. A head marker on the daemon, an empty volume `arcave-head-<compose project>-<uuid>`, names it; `savepoint create`, a rollback, `up` and a revert write it, `down` clears it. `arcave status` shows it as `head`, beside the `deployment` the containers were built from. The marker never fails a command: one that cannot be written is a notice, and the next savepoint is recorded without a parent. See [The head marker](../providers/compose/internals.md#the-head-marker).
- **A savepoint records the runtime it was taken on**, in `detail.runtime`. A rollback or `up` onto another — Docker Desktop, Docker Engine or Podman — warns before anything stops and adds a `runtime-changed` notice, then goes ahead. A version upgrade does not warn. See [output](../providers/compose/output.md).
- **A rollback names the volumes it keeps.** A named volume added since the savepoint still stays with its data; each is now named in a `volume-undeclared` notice. See [A volume added since the savepoint stays](../providers/compose/rollback_and_deployment.md#a-volume-added-since-the-savepoint-stays).
- **Every network and named volume a rollback, `up` or revert creates carries `io.arcave.origin.*` labels** naming the build that created it: arcave project, session, savepoint and `created-at`. See [A deployment lives in the daemon](../providers/compose/rollback_and_deployment.md#a-deployment-lives-in-the-daemon).
- **`session remove`'s result has `notices`** when the current session it removed is still named by `.arcave/current_session`; run `arcave session unset`.

## Changed

- **arcave's labels no longer count toward compose's `config-hash`.** A `docker compose up` after a rollback still recreates every container it built, because the spec carries image and engine defaults; see [the limitation](../providers/compose/rollback_and_deployment.md#docker-compose-up-recreates-every-container-a-rollback-built).
- **The storages library's log reaches arcave's**: close, remove and abort failures it swallows, Azure's server-side-copy fallback and the s3 debug output, at arcave's log level and format, tagged `source=slog`.
- **The docs are laid out by what you want to do**: concepts, five use cases with real command output, reference, and a runnable directory per use case under `examples/`. Every page moved.
- **Go 1.27.4.**
- **Dependencies:** docker compose 5.8.1, `compose-go` 2.17.0, `docker/cli` 29.10.1, the MCP `go-sdk` 1.9.0, `bubbletea` 2.2.0, `aws-sdk-go-v2` 1.48.1 with `service/s3` 1.116.1, `klauspost/compress` 1.20.5 and `labstack/echo` 4.16.6. The quickstart example's app: `pgx` 5.9.2, `golang.org/x/crypto` 0.52.0 and `golang.org/x/net` 0.54.0.

## Fixes

- `rollback` and `savepoint create` no longer refuse with `No such image` after `docker build` moved a service's tag while its container still runs on the old build. The old build is loaded back from the store when an earlier savepoint of the session holds it; otherwise the container's writable layer is left out, listed in `not_covered.writable_layers` with the reason `image_gone`, and warned of. See [A service you rebuild](../providers/compose/what_a_savepoint_holds.md#a-service-you-rebuild).
- A rollback builds each network as your compose file declared it, so the `docker compose up` you run afterwards no longer recreates it, and keeps as it stands a network another compose project's containers are on.
- A savepoint record this arcave cannot read, one an earlier version wrote, is skipped with a warning instead of refusing `savepoint create`, `list`, `rollback`, `remove` and `gc` for the whole session; `arcave gc` collects its tree.
- An interrupt during a rollback's first marker write no longer leaves a `recreating` marker that refused every later command on an untouched compose project.

## Good to know before you rely on it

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

The full list is in [Limitations](../reference/limitations.md).

#### Full Changelog: [v0.1.0-alpha.6...v0.1.0-alpha.7](https://github.com/GreenmaskIO/arcave/compare/v0.1.0-alpha.6...v0.1.0-alpha.7)

## Links

- [Documentation](../index.md)
- [Discord](https://discord.com/invite/rKBKvDECfd)
- [Issues](https://github.com/GreenmaskIO/arcave/issues)
