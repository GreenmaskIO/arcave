---
title: Capture labels
description: The arcave.* compose labels that decide what a savepoint captures — per service, per mount and per volume — which backend captures it, how the labels and the config's capture defaults combine, and what a label arcave cannot read does.
keywords: [arcave labels, capture policy, arcave.capture, arcave.mounts.exclude, arcave.hook.pre-capture, writable layer, docker compose labels, cdc]
---

# Capture labels

By default a savepoint captures everything: every named volume, bind mount and anonymous volume, every container's writable layer, and the image every service runs on. `arcave.*` labels in your compose file narrow that, unit by unit, and pick the backend a volume is captured by. The config's [`capture`](configuration.md#capture) section sets the same choices by kind, for everything no label names.

## The labels

On a **service** (`services.<name>.labels`):

| Label | Value | What it decides |
|---|---|---|
| `arcave.capture` | `true` / `false` | Everything of the service: its writable layers, its image, its binds and anonymous volumes. A named volume follows it only when **every** service mounting the volume says `false`. |
| `arcave.mounts.exclude` | comma-separated mount targets | Those mounts are left out. Reaches a named volume mounted at that target too. |
| `arcave.mounts.include` | comma-separated mount targets | Those mounts are captured, whatever the config or the service's `arcave.capture` says. |
| `arcave.mounts.fullcopy` | comma-separated mount targets | Those mounts are captured by `fullcopy`. |
| `arcave.mounts.cdc` | comma-separated mount targets | Those mounts are captured by `cdc`. |
| `arcave.volume.backend` | `fullcopy` / `cdc` | The default backend of the service's binds and anonymous volumes (not its named volumes). |
| `arcave.writable-layer.capture` | `true` / `false` | The writable layers of the service's containers. |
| `arcave.writable-layer.backend` | `dedupcopy` / `fullcopy` | How those layers are stored; see [`writable_layers`](configuration.md#writable_layers). |
| `arcave.image.capture` | `true` / `false` | The bytes of the image the service's `image:` names. |
| `arcave.image.restore` | `current` / `savepoint` | The build a rollback puts a service on when the savepoint holds no writable layer of it: what its `image:` names then (`current`, the default), or the image the savepoint recorded (`savepoint`); see [A service you rebuild](what_a_savepoint_holds.md#a-service-you-rebuild). It decides nothing a savepoint captures. |
| `arcave.capture.mode` | `stop` / `pause` / `live` | How the service is held still while a savepoint captures it; see [Capture modes](capture_modes.md). |
| `arcave.hook.pre-capture` | a command | Run in each running replica before the service is held still; see [Hooks](hooks.md#preparing-the-application). |
| `arcave.hook.post-capture` | a command | Run in each replica once the project is back. |
| `arcave.hook.<phase>.user` | a user, `uid` or `uid:gid` | The user the hook runs as; the container's by default. |
| `arcave.hook.<phase>.timeout` | a Go duration (`30s`, `2m`) | How long the hook may run in one replica; [`capture.hooks.timeout`](configuration.md#capture) by default. |
| `arcave.hook.<phase>.on-error` | `fail` / `continue` | What a failed hook does; [`capture.hooks.on_error`](configuration.md#capture) by default. |

On a **named volume** (`volumes.<name>.labels`):

| Label | Value | What it decides |
|---|---|---|
| `arcave.capture` | `true` / `false` | That volume. |
| `arcave.backend` | `fullcopy` / `cdc` | The backend that volume is captured by. |

A bind or an anonymous volume has no labels of its own: it is steered from its service, by its target. An `arcave.*` label on an anonymous volume (the long syntax's `volume.labels`) is refused. A target in a list must be one the service itself mounts — a bind, an anonymous volume or a named volume. Any other `arcave.*` key is refused.

## Which one wins

The most specific label wins:

1. A named volume's own label.
2. The service's target lists — `arcave.mounts.exclude`/`include` for whether, `arcave.mounts.fullcopy`/`cdc` for the backend.
3. The service's defaults — `arcave.capture`, `arcave.volume.backend`.
4. The config: [`capture.*`](configuration.md#capture), [`snapshot.backend`](configuration.md#snapshot) and [`writable_layers.backend`](configuration.md#writable_layers).

`arcave.capture.mode` stands alone: the service's own label, else [`capture.mode`](configuration.md#capture). A rollback's safety snapshot ignores both and stops every service. So do the hooks: a setting their labels leave out is [`capture.hooks.*`](configuration.md#capture)'s, and a rollback runs none.

`arcave.writable-layer.capture` and `arcave.image.capture` sit at step 2 for their own unit: they override the service's `arcave.capture`.

A named volume several services mount is left out if any of them excludes its target, and captured if any of them includes it. If two of them list it for different backends, that is an error.

## Where the labels are read

arcave reads the running compose project, not your compose file: a service's labels come from its first container, a named volume's from the volume as Docker created it. A changed service label takes effect once `docker compose up` has recreated the containers. A rollback reads `arcave.image.restore` from the savepoint, as the label stood when it was taken. Docker cannot relabel an existing volume, so for a named volume that already exists, put `arcave.mounts.exclude` on the service mounting it instead.

## Examples

Leave a cache directory out of a service:

```yaml
services:
  app:
    image: myapp:latest
    labels:
      arcave.mounts.exclude: /app/cache
    volumes:
      - ./src:/app/src
      - type: volume
        target: /app/cache
```

Skip the writable layer of a stateless service, whose image already holds everything it needs:

```yaml
services:
  web:
    image: nginx:1.27
    labels:
      arcave.writable-layer.capture: "false"
```

Capture one large volume with `cdc`, so each savepoint stores only what changed, while the rest stay on the default backend:

```yaml
services:
  db:
    image: postgres:16
    volumes:
      - pgdata:/var/lib/postgresql/data
volumes:
  pgdata:
    labels:
      arcave.backend: cdc
```

Capture a database without restarting it: frozen for the capture, resumed after it, crash-consistent:

```yaml
services:
  db:
    image: postgres:16
    labels:
      arcave.capture.mode: pause
```

Quote `"true"` and `"false"`: compose labels are strings.

## What a bad label does

A label arcave cannot act on — an unknown `arcave.*` key, a value it does not accept, a target the service does not mount, a target both included and excluded, a hook command that does not parse or a hook setting with no hook beside it — fails `savepoint create` before anything is stopped:

Error: `invalid capture policy label`, naming the label, the service and what is wrong:

| Label | Why |
|---|---|
| `arcave.capture="no"` | want `true` or `false` |
| `arcave.hook.pre-capture.timeout="5"` | want a duration, e.g. `30s` |
| `arcave.hook.post-capture.user="root"` | no `arcave.hook.post-capture` beside it |
| `arcave.hook.pre-capture="sh -c 'oops"` | the command does not parse |
| `arcave.hook.post-capture="sync && echo ok"` | a shell operator outside quotes: run it through `sh -c` |

A rollback does not fail on one: its safety snapshot logs a warning and follows the config, and captures everything the rollback is about to overwrite whatever its labels say.

## What was left out

Everything a savepoint did not capture is listed in the record's `detail.not_covered` — a left-out mount under `mounts` with `reason: excluded` and the label that said so, a skipped layer under `writable_layers`, a skipped image under `images` — and spelled out in `summary.notices`; once a rollback deployed it, [`arcave status`](../../reference/cli/status.md) says what it did not put back. See [Output](../../reference/output.md#the-savepoint-record).

A rollback puts back what the savepoint holds, whatever the labels say now:

- **An excluded anonymous volume comes back empty**, because the rollback rebuilds the container and nothing is restored into it. An excluded named volume or bind keeps whatever it holds at the time of the rollback.
- **A container whose layer was not captured** is rebuilt from its service's image, without the changes it made to its own filesystem: the image its tag names at the time of the rollback, unless `arcave.image.restore: savepoint`.
- **A service whose image was not captured** needs the image in the daemon or a registry that serves it. An image no registry holds — one built locally — and the daemon no longer has is refused before anything is stopped.

Each savepoint's recorded spec carries `io.arcave.capture.*` labels stating what arcave decided for every unit and why; they are arcave's own and are never read as policy.
