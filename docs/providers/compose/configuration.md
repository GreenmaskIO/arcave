---
title: Compose provider configuration
description: What the compose provider adds to the arcave configuration — naming the compose project, its flags, the docker, compose, snapshot, writable_layers, capture and backends sections, and the Docker variables it reads.
keywords: [arcave configuration, compose provider, ARCAVE_COMPOSE_PROJECT_NAME, docker, compose, snapshot, writable_layers, capture, backends, cdc, restic, DOCKER_HOST]
---

# Compose provider configuration

## Naming the project

```shell title="Per invocation"
arcave -p myapp savepoint create before-migration
```

```shell title="Once per shell"
export ARCAVE_COMPOSE_PROJECT_NAME=myapp
arcave savepoint create before-migration
```

Without either:

```text
no compose project named: pass -p/--project-name, or set ARCAVE_COMPOSE_PROJECT_NAME
```

`ARCAVE_PROJECT_NAME` is another thing: the storage tenant `project.name`. See [Environment variables](../../reference/environment_variables.md#arcave_project_name).

## `ARCAVE_COMPOSE_PROJECT_NAME`

The compose project `savepoint create`, `savepoint list`, `savepoint remove` and `rollback` act on — the same thing `-p/--project-name` names, as `docker compose ls` shows it, and beaten by it. It is not a config key: one directory may hold several compose projects. `gc` ignores it, since it covers every compose project of a session.

```shell title="Name the compose project once per shell"
export ARCAVE_COMPOSE_PROJECT_NAME=myapp
arcave savepoint create nightly
```

```shell title="Two compose projects under one tenant"
arcave -p myapp-blue savepoint create nightly
arcave -p myapp-green savepoint create nightly
```

Both compose projects store under the tenant `project.name` from the config file, in [store roots](../../internals/storage_layout.md) that differ in their last segment.

## Flags

| Flag | Default | Config key | Description |
|---|---|---|---|
| `--provider-progress` | `log` | `compose.progress` | Where compose's own progress goes: `log`, `tty` or `quiet`. |

Every other key of the compose provider is set in `.arcave/config.yaml` or through its `ARCAVE_<KEY>` variable, with no flag of its own: `ARCAVE_COMPOSE_WAIT_TIMEOUT=5m arcave rollback latest` raises the health-check wait for one run.

## `docker`

How arcave reaches the daemon. Honoured by both halves of the Docker client, so the SDK and the compose runner can never silently target different daemons.

| Key | Type | Default | Description |
|---|---|---|---|
| `docker.host` | string | `""` | Daemon endpoint, e.g. `unix:///var/run/docker.sock`. Empty means read the environment. |
| `docker.api_version` | string | `""` | Pin the API version. |
| `docker.context` | string | `""` | The Docker context to use. |
| `docker.cert_path` | string | `""` | A directory holding `ca.pem`, `cert.pem` and `key.pem` — the `DOCKER_CERT_PATH` convention. |
| `docker.ca_file` | string | `""` | Override the CA file on its own. |
| `docker.cert_file` | string | `""` | Override the certificate file on its own. |
| `docker.key_file` | string | `""` | Override the key file on its own. |
| `docker.skip_tls_verify` | bool | `false` | Turn TLS on and accept any certificate the daemon presents. For test stands only: a connection to the wrong daemon goes unnoticed. |

The three `*_file` keys exist for certificates that do not follow the `cert_path` naming convention. `docker.cert_path` needs all three files in its directory; for a daemon that asks for no client certificate, set `docker.ca_file`. Any of these files turns TLS on, and the daemon's certificate is then verified. A Docker context carries its own TLS settings, and these keys do not apply to it.

With no `docker.host` or `docker.context`, empty TLS keys beside a `tcp://` or schemeless `DOCKER_HOST` fall back to `DOCKER_TLS_VERIFY` and `DOCKER_CERT_PATH`: see [Variables that are not arcave's](#dockers-variables). The same keys reach a Podman daemon behind TLS.

`docker.host` and `docker.context` both name a daemon, so set at most one; a client certificate needs both halves. These are checked when a command connects, not when the config is read:

* `docker.host and docker.context are mutually exclusive`
* `docker.cert_file is set but docker.key_file is missing`

## `compose`

How patient arcave is with the project, how loudly compose reports its own progress, and what a rollback does with volumes a taken-down project left behind.

| Key | Flag | Default | Description |
|---|---|---|---|
| `compose.wait_timeout` | — | `2m0s` | How long to wait for services to become healthy after a start. |
| `compose.stop_timeout` | — | `10s` | The least time a container gets to exit on its own before it is killed; a service's `stop_grace_period` raises it. |
| `compose.progress` | `--provider-progress` | `log` | Where compose's own progress goes: `log`, `tty` or `quiet`. |
| `compose.leftover_volumes` | — | `overwrite` | What a rollback does when the compose project has no containers but still owns named volumes the savepoint restores into: `overwrite` them, each named in the result's warnings and `leftover_volumes`, or `refuse`. |

**`wait_timeout` must be positive.** "Wait forever" is not on offer: it is exactly the failure this bound exists to turn into an error, since a crash-looping container with `restart: always` would otherwise hold a savepoint open indefinitely.

```text
compose.wait_timeout must be a positive duration, got -5s
```

**`stop_timeout` matters more here than it does to `docker compose stop`.** arcave captures the volumes the moment the containers are down, so a database killed mid-shutdown is captured mid-shutdown — and the command still reports success, with a warning naming the killed container. It is a floor: every stop waits up to the longest `stop_grace_period` the project's services declare, when that is longer. Zero means "unset" and the default applies, so an immediate kill is spelled `1s`, not `0`. A negative value is refused:

```text
compose.stop_timeout must not be negative, got -1s
```

**`progress` selects a channel, not a format.** A log record is rendered by `log.format` like any other.

| Value | Effect |
|---|---|
| `log` | Each compose event becomes an arcave log record — one channel, one format. |
| `tty` | Compose's own redrawing renderer, at the cost of a second format on stderr. |
| `quiet` | Nothing but arcave's own log lines. |

All three keep compose off stdout, which carries the result and nothing else.

```text
unsupported compose.progress "loud" (supported: log, tty, quiet)
```

**`leftover_volumes` matters only for a compose project that is not running** — never started, or taken down with `docker compose down`, which leaves named volumes behind. A running project is always overwritten; that is what a rollback is for. [`arcave up`](../../reference/cli/up.md) ignores the key: a leftover volume always refuses an `up`, unless `--force` drops it. `refuse` fails before anything is created:

```text
compose project is not running but its volumes survive: myapp_pgdata
```

```text
unsupported compose.leftover_volumes "keep" (supported: overwrite, refuse)
```

## `snapshot`

Which backend captures a **new** savepoint.

| Key | Type | Default | Description |
|---|---|---|---|
| `snapshot.backend` | string | `fullcopy` | `fullcopy` or `cdc`. |

A rollback reads the backend out of the record it is applying, so changing this never orphans an existing savepoint: you can switch to `cdc` today and still roll back to last week's `fullcopy` savepoints.

| | `fullcopy` | `cdc` |
|---|---|---|
| How it captures a volume | One archive per volume per savepoint, streamed through the daemon and zstd-compressed | Content-defined chunking into a restic repository that outlives any one savepoint |
| What a second savepoint costs | Full volume size again, compressed | Only the chunks that changed |
| What it needs | Nothing beyond Docker | Pulls and runs `restic/restic` containers |

This key covers volumes only; writable layers are [`writable_layers`](#writable_layers). A label can pick another backend for one volume — see [Capture labels](capture_labels.md).

```text
unsupported snapshot.backend "restic" (supported: fullcopy, cdc)
```

## `writable_layers`

How a **new** savepoint stores each container's writable layer.

| Key | Type | Default | Description |
|---|---|---|---|
| `writable_layers.backend` | string | `dedupcopy` | `dedupcopy` or `fullcopy`. |

`dedupcopy` splits each committed layer into the blob store every savepoint of the compose project shares, so a base layer every savepoint carries is written once — see [Shared blobs](internals.md#shared-blobs). `fullcopy` stores each layer whole, as one `image.tar`. The service label `arcave.writable-layer.backend` overrides it for one service. The images services run on are always stored deduplicated, whatever this key says. Like `snapshot.backend`, it applies to new savepoints only: a rollback reads each layer back the way its record says it was stored.

```text
unsupported writable_layers.backend "zstd" (supported: dedupcopy, fullcopy)
```

## `capture`

How a savepoint holds the services still, which kinds of unit it captures, and how its hooks behave, when no [capture label](capture_labels.md) says otherwise. Everything is on by default.

| Key | Type | Default | Description |
|---|---|---|---|
| `capture.mode` | string | `stop` | How a service is held still while a savepoint captures it: `stop`, `pause` or `live`. See [Capture modes](capture_modes.md). A rollback's safety snapshot always stops. |
| `capture.writable_layers` | bool | `true` | Every container's writable layer. |
| `capture.images` | bool | `true` | The image each service's `image:` names. |
| `capture.volumes.named` | bool | `true` | Named volumes. |
| `capture.volumes.bind` | bool | `true` | Bind mounts. |
| `capture.volumes.anonymous` | bool | `true` | Anonymous volumes. |
| `capture.hooks.timeout` | duration | `60s` | How long one [hook](hooks.md#preparing-the-application) may run in one replica, when its `.timeout` label does not say. Zero means "unset"; a negative value is refused. |
| `capture.hooks.on_error` | string | `fail` | What a failed hook does when its `.on-error` label does not say: `fail` fails the command, `continue` warns and goes on. |

```text
unsupported capture.mode "freeze" (supported: stop, pause, live)
unsupported capture.hooks.on_error "ignore" (supported: fail, continue)
```

These are the defaults a label overrides: `capture.volumes.bind: false` with `arcave.mounts.include: /app/data` on one service captures that one bind and no other. They steer a running compose project without recreating it, which a label cannot. What a savepoint left out is listed in its `detail.not_covered` and spelled out in `summary.notices`.

## `backends`

One optional subsection per backend. A project that never uses a backend does not configure it, and an absent section is not an error — arcave resolves the defaults either way, because a rollback restores through the backend its record names.

### `backends.fullcopy`

| Key | Type | Default | Description |
|---|---|---|---|
| `compression` | string | `zstd` | `zstd` stores each volume's archive as `data.tar.zst`, at zstd's default level. `none` stores the tar as is, as `data.tar`. |

The record names the format each capture was stored in, so changing this applies to new savepoints only: a rollback and a remove read each archive the way its record says. A savepoint's `size_bytes` is the tar, its `stored_bytes` what reached the store.

```text
unsupported backends.fullcopy.compression "gzip" (supported: zstd, none)
```

### `backends.cdc`

| Key | Type | Default | Description |
|---|---|---|---|
| `restore_mode` | string | `incremental` | `incremental` writes over the live data, sending only what differs and deleting what the savepoint does not carry. `wipe` clears the mount and writes it back whole. |
| `overwrite` | string | `always` | Governs an incremental restore only. `always` checks the content of every file the savepoint carries and writes back only the parts that differ; `if-changed` skips that check for a file whose size and modification time match. |
| `image` | string | `restic/restic:0.19.1` | The restic image every one-shot container runs. `--delete`/`--overwrite` need restic 0.17 or newer; it needs a shell too, see below the table. |
| `transport` | string | `stdio` | How a restic container reaches its repository: `stdio`, over the Docker API, or `tcp`, over a loopback server. |
| `server_address` | string | `127.0.0.1:0` | `tcp` only. What arcave's restic server binds. Must be `host:port`. |
| `server_scheme` | string | `http` | `tcp` only. The scheme the container fetches the repository over: `http`, or `https` for a TLS proxy in front of it. |
| `container_host` | string | `host.docker.internal` | `tcp` only. That server's hostname **as the container sees it**, on the bridge path. Ignored under host networking. |
| `network_mode` | string | `auto` | `tcp` only. How a restic container reaches the server: `auto`, `host` or `bridge`. |

With the defaults, a restore writes over the live data: it reads every file the savepoint carries, writes back only the parts that differ, and deletes what the savepoint does not carry. `overwrite: if-changed` saves the reading for files whose size and modification time match.

**What `transport` decides.** restic in its container needs a way to its repository, which arcave keeps in your storage.

| Value | Behaviour |
|---|---|
| `stdio` | arcave serves the repository over a `docker exec` stream into the restic container. Nothing listens, no port is opened, and no network setting matters, so it works with any daemon arcave reaches, a remote `DOCKER_HOST` included. The default. Every byte goes through the daemon's `docker exec` stream, so a full restore runs slower than over `tcp` wherever the engine's network is faster than that stream — see the [measured speeds](requirements.md#container-engines). |
| `tcp` | arcave runs a restic server on your loopback for the duration of a command, and the container dials it. Configured by the four keys below `transport`, which are read and checked only under it; the way to the network's speed, and the alternative wherever `stdio` does not run. |

A custom `image` must ship `/bin/sh`, `cat` and `sleep`: restic runs behind a small shell script that stops it and lets the daemon remove its container once arcave is gone. Under `stdio` it needs `mkfifo` too: arcave copies a second script into each restic container, which starts restic, is restic's relay to its repository, and is the bridge arcave serves the repository through with `docker exec`. The default image, Alpine with busybox, ships all of them; a distroless or `scratch` restic image does not, and fails on the first command.

**Why port `0`.** The kernel picks the port. A fixed one would collide between two arcave processes — a CLI run and an `arcave mcp` server, or two projects — and would be a predictable address on your loopback for anything else on the machine.

**What `network_mode` decides.** Under `tcp`, a restic container has to reach a server on your host loopback, and how it does that differs per platform.

| Value | Behaviour |
|---|---|
| `auto` | Probes the daemon while the command wires itself up: a native Linux daemon gets host networking, anything else the bridge and `container_host`. The default, because one config then runs everywhere. |
| `host` | Joins the containers to the host's network namespace, so the loopback bind is reachable as `127.0.0.1`. Linux daemons only. |
| `bridge` | Keeps the default network and reaches the host by `container_host`. The way out for a remote or rootless daemon, which `auto` reads as local. |

The server itself speaks plain HTTP. `server_scheme: https` is for putting a TLS proxy in front of it, not for making arcave serve TLS.

On Docker Desktop for macOS the `cdc` backend cannot capture a **host bind mount** — see [`cdc` and host bind mounts on macOS](backends.md#cdc-and-host-bind-mounts-on-macos).

```text
unsupported backends.cdc.restore_mode "partial" (supported: wipe, incremental)
unsupported backends.cdc.transport "ssh" (supported: stdio, tcp)
unsupported backends.cdc.overwrite "never" (supported: if-changed, always)
backends.cdc.server_address "127.0.0.1" is not a host:port address: …
unsupported backends.cdc.network_mode "none" (supported: auto, host, bridge)
```

## MCP tools

`savepoint_create`, `rollback` and `up` take the compose provider's `wait_timeout`:

| Argument | Required | Description |
|---|---|---|
| `wait_timeout` | no | How long to wait for services to become healthy on restart, e.g. `2m` or `90s`. Omit for the project's own bound. |

`wait_timeout` takes a unit-bearing duration in every tool that accepts it. A bare number is refused:

```text
wait_timeout "120": want a unit-bearing value like 2m, 90s or 1h30m
```

## Docker's variables

`DOCKER_HOST` and `DOCKER_CONTEXT` are read by the Docker client when the [`docker` section](#docker) leaves the matching key empty, which is the default.

`DOCKER_TLS_VERIFY` and `DOCKER_CERT_PATH` count only beside a `tcp://` `DOCKER_HOST`, or one with no scheme, which the Docker client reads as `tcp://`, with no `docker.host` or `docker.context` set; a Docker context carries its own TLS settings. `DOCKER_TLS_VERIFY`, at any non-empty value, brings in `DOCKER_CERT_PATH`, which acts as `docker.cert_path`, under the same requirement of all three files, unless `docker.cert_path`, `ca_file`, `cert_file` or `key_file` is set. Alone, `DOCKER_CERT_PATH` turns nothing on. Unlike the docker CLI, it has no `~/.docker` default, so `DOCKER_TLS_VERIFY` without it is refused. `DOCKER_TLS` is not read.

Podman's `CONTAINER_HOST` is not read: see [Connecting to Podman](requirements.md#connecting-to-podman).
