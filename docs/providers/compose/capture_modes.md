---
title: "Capture modes: stop, pause, live"
description: How a savepoint holds each service still while it copies the data — stop, pause or live — what each one guarantees, and how arcave brings a frozen or half-held compose project back to running.
keywords: [arcave capture mode, docker pause, crash-consistent, savepoint without downtime, arcave.capture.mode, arcave.hook.pre-capture, capture hooks, postgres checkpoint, docker compose]
---

# Capture modes: stop, pause, live

A savepoint copies volumes while nothing writes to them. By default arcave gets there by stopping the services, which costs a restart: connections drop, caches go cold. The capture mode chooses how each service is held still instead.

| Mode | What happens to the service | What the copy is |
|---|---|---|
| `stop` (default) | Stopped before the capture, started after it. | Consistent: the service shut down cleanly. |
| `pause` | Frozen with `docker pause` before the capture, resumed after it. | Crash-consistent: the volumes as they were at one instant. |
| `live` | Left running. | Whatever the volumes hold while the copy reads them. |

Set it per service with the [`arcave.capture.mode`](capture_labels.md) label, or for every service no label names with [`capture.mode`](configuration.md#capture):

```yaml
services:
  db:
    image: postgres:16
    labels:
      arcave.capture.mode: pause
    volumes:
      - pgdata:/var/lib/postgresql/data
volumes:
  pgdata: {}
```

## The project is stopped, on purpose

`savepoint create` and `rollback` stop the project's services before they read or write a byte, and start them again afterwards. Listing, removing savepoints and the `session` commands never touch the running project.

This is the design's central trade. A running database holds state in memory and in files it is midway through writing; copying those files produces a snapshot that may not restore. Stopping the containers first is what makes "consistent" a claim arcave can actually make for every service a compose file might hold — Postgres, MySQL, Redis, Mongo and whatever else — rather than one engine at a time.

The cost is downtime, proportional to the data being moved plus the time your services take to become healthy again. A service that recovers from a crash on its own — a database replaying its journal — can be frozen with `docker pause` instead, by `arcave.capture.mode: pause`: no restart, and a crash-consistent copy.

:::note
`savepoint create` stops the containers, it never removes them: the same containers start again, nothing is recreated, and nothing on the host is touched beyond the data being captured. A rollback is different — it removes the containers and creates them again from the savepoint's spec, see [What a rollback restores](rollback_and_deployment.md).
:::

Two bounds control that window, and both are configurable: [`compose.stop_timeout`](configuration.md#compose) is the least time a container gets to exit on its own before it is killed — a service's `stop_grace_period` raises it — and [`compose.wait_timeout`](configuration.md#compose) is how long arcave waits for health checks after the restart. The stop timeout matters more here than it does to plain `docker compose stop`: arcave captures the volumes the moment the containers are down, so a database killed mid-shutdown is captured mid-shutdown.

## `pause`: no restart, crash-consistent

`docker pause` freezes every process of the container. While it is frozen nothing it runs can change its volumes, so the copy is a snapshot of one instant — what a power cut would leave on disk. Postgres, MySQL/InnoDB, MongoDB/WiredTiger and Redis with AOF recover from that state on their next start, replaying their own journal, exactly as after a filesystem snapshot. Nothing is restarted, and clients keep their connections: a query sent while the service is frozen waits on TCP and is answered once it is resumed.

For the copy to be recoverable, everything the database needs to recover must be in volumes the savepoint captures: for Postgres both `PGDATA` and `pg_wal`, if you moved the WAL to a volume of its own.

A service with a health check reads `unhealthy` while it is frozen, and Docker keeps saying so after the resume until its next probe; Podman reads `reset` until then. arcave waits for that probe before it goes on — at most one health check interval — so a service that waits on it with `condition: service_healthy` is not refused.

## `live`: consistency is yours

A `live` service is not held at all: its volumes are copied while it writes to them, and a copy of a volume being written can be torn. Use it only where that is fine:

- the volume is a filesystem snapshot already (ZFS, LVM) and the service's own tooling made it consistent;
- the service is stopped or quiesced by something outside arcave;
- an inconsistent copy is acceptable — a cache, a scratch directory.

To prepare the application before it is held — a checkpoint, a maintenance switch, a lock — see [Hooks](hooks.md).

## Coming back

Whatever state the project was in, a `savepoint create` leaves it running. Every service it froze is resumed, and so is every replica that was already frozen — paused by you, or by an arcave run that was killed halfway — with a warning naming it. Then the whole compose project is started, as after a `stop`. There is no marker of what a run did: the next run converges on its own.

A rollback replaces the project, so it always stops it. A frozen replica is resumed first, with a warning, and the rollback's safety snapshot is always taken with `stop`, whatever the labels or the config say.

## In the progress output

Whatever the modes, the hold is one step, `savepoint.hold`, and the way back one more, `savepoint.release`; a replica found paused is a warning on them. Under them, `compose.stop` and `compose.start` show compose's containers, and `hook.pre-capture` and `hook.post-capture` a `hook` step per replica. See [Output](../../reference/output.md#step-kinds).

## Limits

### The project is stopped for every operation

`savepoint create` and `rollback` stop the services, move the data, and start them again. Expect seconds on a small project, and minutes when the volumes are large or the services are slow to start. Stopping is what keeps the data consistent. It is also why arcave suits environments that are allowed to go down, and not production.

A service with `arcave.capture.mode: pause` is frozen instead of stopped for a savepoint, and its copy is crash-consistent; a rollback still stops everything.

### A paused project does not stay paused

`savepoint create` and `rollback` resume every replica they find frozen, yours included, with a warning: a savepoint leaves the compose project running, and a rollback replaces it. A pause that the engine cannot do — Podman rootless on cgroup v1 — fails the savepoint before anything is captured, and the project is started back.

### A slow shutdown can be captured mid-crash

A container that doesn't shut down within [`compose.stop_timeout`](configuration.md#compose), or within its own `stop_grace_period` if that is longer, is killed. Its volume is then captured as it was at the moment it was killed, and a database will have to recover from that state on its next start. The savepoint still reports success. The killed container is named in a warning and in the savepoint's `detail.not_covered.killed_containers`. Give slow services a long enough `stop_grace_period`.

### A service without a health check counts as up

arcave waits for health checks after every restart. A service without one counts as up as soon as its container starts. A savepoint may then capture a database that hasn't finished starting, and a rollback may report success before the project is usable. Give every stateful service a health check. arcave doesn't warn when one is missing.
