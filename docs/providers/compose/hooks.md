---
title: Capture hooks
description: Commands arcave runs inside your services around a savepoint — arcave.hook.pre-capture and post-capture, when and how they run, what a failure does, and recipes for Postgres, Redis and MongoDB.
keywords: [arcave hooks, arcave.hook.pre-capture, post-capture, capture hooks, postgres checkpoint, docker compose]
---

# Capture hooks

## Preparing the application

A hook is a command arcave runs inside a service's containers around the capture, as `docker exec` would: `arcave.hook.pre-capture` before the service is held still, `arcave.hook.post-capture` once everything is back. Use them to flush what a mode alone does not — a checkpoint, a maintenance switch, a lock:

```yaml
services:
  db:
    image: postgres:16
    labels:
      arcave.capture.mode: pause
      arcave.hook.pre-capture: sh -c 'psql -U "$$POSTGRES_USER" -c CHECKPOINT'
      arcave.hook.pre-capture.timeout: 2m
  app:
    labels:
      arcave.hook.pre-capture: /app/bin/maintenance on
      arcave.hook.post-capture: /app/bin/maintenance off
      arcave.hook.post-capture.on-error: continue
```

- **When.** `pre-capture` runs in every running replica of the service, before anything is stopped or frozen. `post-capture` runs in every replica once the whole project is started and resumed, whether its `pre-capture` ran or not, and even after a failed capture or a failed start.
- **How.** The command is split into words as a shell would and run without one: a pipe, a `&&` or a variable needs `sh -c '…'`. Compose interpolates `$` in labels, so write `$$` for one the shell should see. `.user` runs it as another user, `.timeout` bounds it (a Go duration; default [`capture.hooks.timeout`](configuration.md#capture), 60s).
- **All at once.** Every hook of a phase runs at the same time, in every service; there is no order between services. When one service's hook must run before another's, have one hook do both steps.
- **On failure.** A non-zero exit, a timeout or an exec the daemon refused fails the hook. With `.on-error: fail` (the default, [`capture.hooks.on_error`](configuration.md#capture)) a failed `pre-capture` hook fails the savepoint before anything is held; nothing is captured, the other hooks still run to their end, and the `post-capture` hooks still run. A failed `post-capture` hook fails the command after the savepoint is committed: the error names the savepoint, which exists and is complete. With `.on-error: continue` the failure is a warning: a `pre-capture` one is also recorded in the savepoint's `detail.not_covered.failed_hooks`, and in its `summary.notices`, since the application may not have been prepared. `ARCAVE_CAPTURE_HOOKS_ON_ERROR=continue` lets one run through a broken hook.
- **A replica not running** — frozen, stopped or created — is skipped with a warning; it is captured as it is.
- **Make `post-capture` idempotent.** It runs after a capture that failed too, and its `pre-capture` may not have run — or may still be running: a hook past its timeout is not killed, and can finish after the `post-capture` hook that undoes it.
- **A rollback runs no hook**, its safety snapshot included.

Recipes:

| Service | `pre-capture` | `post-capture` |
|---|---|---|
| Postgres | `sh -c 'psql -U "$$POSTGRES_USER" -c CHECKPOINT'` — shortens the recovery a crash-consistent copy replays | — |
| Redis | `redis-cli SAVE` — the dump on disk is the moment of the capture | — |
| MongoDB | `mongosh --quiet --eval 'db.fsyncLock()'` | `mongosh --quiet --eval 'db.fsyncUnlock()'` |
| Your app | `/app/bin/maintenance on` | `/app/bin/maintenance off` |

`pg_backup_start` is not a pre-capture hook: it is bound to the session that called it, and the hook's session ends with the hook.

## Limits

### Hooks are arcave's own, and run only around a savepoint

* Compose's own `pre_stop` and `post_start` lifecycle hooks are not run by arcave: a savepoint stops and starts the services through the Docker API.
* A [hook](#preparing-the-application) that times out, or whose savepoint is interrupted with Ctrl-C, is not killed: the Docker API cannot stop an exec, so the process runs on in the container. The `post-capture` hooks do not wait for it: a `pre-capture` hook that outlives its timeout may finish after the `post-capture` one that undoes it — a `maintenance on` landing after its `maintenance off`.
* The `post-capture` hooks run within the ten minutes a savepoint has to bring the project back.
* A rollback runs no hook, its safety snapshot included.
* All the hooks of a phase run at once; there is no order between services.

## Related docs

* [Capture modes](capture_modes.md) — how a service is held still while it is captured.
* [Capture labels](capture_labels.md) — every `arcave.hook.*` label.
