---
title: Limitations
description: Every limitation of arcave and of its compose provider, one line each, with the page that owns it.
keywords: [arcave limitations, downtime, point-in-time recovery, storage cost, virtiofs, docker compose]
---

# Limitations

Read this before you build a workflow on arcave. Each row is one limitation, and its page.

## arcave

| Limitation | |
|---|---|
| [No point-in-time recovery](../concepts/rollback.md#no-point-in-time-recovery) | You can go back to a savepoint you took, not to an arbitrary moment in between. |
| [One environment at a time](../concepts/rollback.md#one-environment-at-a-time) | A rollback replaces the project's state rather than starting a second copy beside it. |
| [A rollback puts back the project, not the outside world](../concepts/rollback.md#a-rollback-puts-back-the-project-not-the-outside-world) | Anything outside the environment stays as it is. |
| [An interrupted rollback is not finished for you](../internals/guarantees.md#an-interrupted-rollback-is-not-finished-for-you) | Until you recover, arcave refuses every command that changes the environment but the recovery. |
| [One writer per project](../concepts/environments_and_projects.md#one-writer-per-project) | Only one command that changes something runs in a project at a time. |
| [A fork copies the whole session](../concepts/sessions.md#a-fork-copies-the-whole-session) | `session create --from` copies everything the source session holds. |
| [Encryption hides contents, not shape](../concepts/storage.md#encryption-hides-contents-not-shape) | Names, sizes and the host are not hidden. |
| [SFTP storage does not check host keys](../concepts/storage.md#sftp-storage-does-not-check-host-keys) | The `ssh` storage doesn't verify the server's host key. |
| [gc on a shared store](../concepts/garbage_collection.md#gc-on-a-shared-store) | Run a deleting `arcave gc` only while no other machine works in the session. |
| [Safety snapshots pile up between gc runs](../concepts/garbage_collection.md#safety-snapshots-pile-up-between-gc-runs) | Only a run of `arcave gc` retires them. |

## Docker Compose provider

| Limitation | |
|---|---|
| [The project is stopped for every operation](../providers/compose/capture_modes.md#the-project-is-stopped-for-every-operation) | `savepoint create` and `rollback` stop the services, move the data, and start them again. |
| [A paused project does not stay paused](../providers/compose/capture_modes.md#a-paused-project-does-not-stay-paused) | `savepoint create` and `rollback` resume every replica they find frozen. |
| [A slow shutdown can be captured mid-crash](../providers/compose/capture_modes.md#a-slow-shutdown-can-be-captured-mid-crash) | A container killed at the stop timeout is captured as it was when it was killed. |
| [A service without a health check counts as up](../providers/compose/capture_modes.md#a-service-without-a-health-check-counts-as-up) | It counts as up as soon as its container starts. |
| [Hooks are arcave's own, and run only around a savepoint](../providers/compose/hooks.md#hooks-are-arcaves-own-and-run-only-around-a-savepoint) | Compose's own lifecycle hooks are not run, and a hook past its timeout is not killed. |
| [Some volumes are captured differently than you might expect](../providers/compose/what_a_savepoint_holds.md#some-volumes-are-captured-differently-than-you-might-expect) | `subpath:` mounts, anonymous volumes and unmounted external volumes. |
| [A savepoint holds only what its labels and config let it](../providers/compose/what_a_savepoint_holds.md#a-savepoint-holds-only-what-its-labels-and-config-let-it) | A rollback can't put back what was left out. |
| [A savepoint taken while a container runs on a dropped build](../providers/compose/what_a_savepoint_holds.md#a-savepoint-taken-while-a-container-runs-on-a-dropped-build) | Without a stored copy of the old build, its layer is left out and its `ENV`, `CMD` and `ENTRYPOINT` are recorded as declared. |
| [Some compose settings do not survive a rollback](../providers/compose/rollback_and_deployment.md#some-compose-settings-do-not-survive-a-rollback) | arcave rebuilds the project from what Docker reports, and Docker doesn't keep everything a compose file says. |
| [`docker compose up` recreates every container a rollback built](../providers/compose/rollback_and_deployment.md#docker-compose-up-recreates-every-container-a-rollback-built) | Volume data stays; the container files a rollback restored are dropped. |
| [`docker compose run` recreates the services it depends on](../providers/compose/rollback_and_deployment.md#docker-compose-run-recreates-the-services-it-depends-on) | After a rollback, run a service with `depends_on` with `--no-deps`. |
| [A network the project created and later declared `external` is still its own](../providers/compose/rollback_and_deployment.md#a-network-the-project-created-and-later-declared-external-is-still-its-own) | A rollback removes and rebuilds it; create an external network with `docker network create`. |
| [A failed rollback can leave anonymous volumes behind](../providers/compose/rollback_and_deployment.md#a-failed-rollback-can-leave-anonymous-volumes-behind) | The anonymous volumes of the containers it built and then removed stay in Docker. |
| [A bind the daemon can only read fails the rollback after the stop](../providers/compose/rollback_and_deployment.md#a-bind-the-daemon-can-only-read-fails-the-rollback-after-the-stop) | The project is left `inconsistent`; make the bind writable, then `down --force` and `up`. |
| [A volume added since the savepoint stays](../providers/compose/rollback_and_deployment.md#a-volume-added-since-the-savepoint-stays) | A rollback keeps it with its data and names it; the next savepoint captures it. |
| [A rollback without a safety snapshot goes by the savepoint's spec](../providers/compose/rollback_and_deployment.md#a-rollback-without-a-safety-snapshot-goes-by-the-savepoints-spec) | A network the live project declares and the savepoint doesn't stays in Docker. |
| [A volume prune can delete the inflight marker](../providers/compose/rollback_and_deployment.md#a-volume-prune-can-delete-the-inflight-marker) | Don't prune volumes while a rollback is interrupted, or while arcave runs on the daemon. |
| [Bind mounts are shared by every daemon of the machine](../providers/compose/rollback_and_deployment.md#bind-mounts-are-shared-by-every-daemon-of-the-machine) | A half-written bind is marked under one daemon only. |
| [Podman's image blobs are keyed by their compressed digest](../providers/compose/requirements.md#podmans-image-blobs-are-keyed-by-their-compressed-digest) | A Podman release that compresses differently writes them again once. |
| [`cdc` and host bind mounts on macOS](../providers/compose/backends.md#cdc-and-host-bind-mounts-on-macos) | On Docker Desktop for macOS with VirtioFS, `cdc` can fail on a host bind mount. |
| [Removing the head marker loses a link, not data](../providers/compose/internals.md#removing-the-head-marker-loses-a-link-not-data) | A volume prune can delete it; the next savepoint is recorded without its parent. |
| [What the head marker does not catch](../providers/compose/internals.md#what-the-head-marker-does-not-catch) | A savepoint's parent can skip a savepoint; an older arcave does not move the marker. |
| [gc frees space in more than one run](../providers/compose/internals.md#gc-frees-space-in-more-than-one-run) | An unused image and an interrupted prune take a second run. |
| [Some layer tags gc never judges](../providers/compose/internals.md#some-layer-tags-gc-never-judges) | A tag of a compose project no session holds stays. |

## Next step

[Troubleshooting](troubleshooting.md) — recovering when something has already gone wrong.
