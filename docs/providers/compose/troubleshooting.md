---
title: Compose provider troubleshooting
description: The compose provider's errors — a missing or torn-down compose project, volumes, labels, hooks, health checks, the Docker daemon and the cdc backend — each with what happened and what to do.
keywords: [arcave troubleshooting, compose provider, docker daemon, health check, hooks, cdc, restic]
---

# Compose provider troubleshooting

Each entry names the symptom as arcave reports it, what happened, and what to do.

## What is deployed, and why a container lost its files

**Symptom.** Tests fail against an environment you rolled back earlier, or files written inside a container after a rollback are gone, while its volumes are intact.

**What happened.** Something recreated the container outside arcave, most often `docker compose up` of your own compose file: it builds the container on the image the file names, which drops the writable layer the rollback put back.

**The remedy.** Ask the daemon what it runs:

```shell
arcave status
```

It names the savepoint a rollback deployed and warns of every container recreated since (`replica-recreated`), failed, unhealthy or missing. To keep today's state take a savepoint; to get the rolled-back one back, roll back to it again.

## No compose project named

```text
no compose project named: pass -p/--project-name, or set ARCAVE_COMPOSE_PROJECT_NAME
```

The `savepoint` commands and `rollback` act on one compose project, and nothing guesses which.

```shell
arcave -p myapp savepoint list
```

The name is what `docker compose ls` shows in the first column: the compose file's `name:` if it declares one, and the directory name otherwise. Export it as `ARCAVE_COMPOSE_PROJECT_NAME`, not `ARCAVE_PROJECT_NAME`: that one is the [storage tenant](../../reference/environment_variables.md#arcave_project_name).

## No containers found

Error: `no containers found`

**What happened.** `savepoint create` found no containers: `docker compose down` was run, or the project was never brought up. Down removes the containers, and with them everything arcave knows about the project.

```shell
docker compose up -d
```

arcave reads the running project from the daemon, not from your compose files. `docker compose stop` is fine — stopped containers still describe the project. A `rollback` needs no containers: it rebuilds the project from the savepoint.

## Leftover volumes of a project with no containers

```text
compose project is not running but its volumes survive: myapp_pgdata
```

A rollback into a project with no containers found named volumes the savepoint would restore into — usually left behind by `docker compose down` — and [`compose.leftover_volumes`](configuration.md#compose) is `refuse`. Nothing was created. Remove the volumes if you do not need them (`docker volume rm myapp_pgdata`), or set `leftover_volumes: overwrite` to have the rollback write over them.

## Daemon already holds the compose project

Error: `the daemon holds the compose project already`

[`arcave up`](../../reference/cli/up.md) builds over nothing, and the daemon still holds containers or volumes of the compose project — a running environment, or the named volumes a `docker compose down` without `-v` left. Nothing was written. Pick by what you want of it:

* **Keep a way back:** `arcave rollback <savepoint>` replaces it behind a safety snapshot.
* **End it first, as arcave does:** `arcave down`, then `arcave up`.
* **Throw it away:** `arcave up --force` drops all of it, with no backup.

## Environment not deployed by arcave

Error: `the environment was not deployed by arcave`

A replica of the compose project carries no `io.arcave.deployment.*` labels: `docker compose up` of your own compose file built or recreated it. Or no replica is left, and containers, volumes or networks of the compose project are — the message lists them. Nothing was removed. `arcave down --force` takes it down; `docker compose down` does too, leaving the named volumes.

## Daemon still holds the compose project after the drop

```text
the daemon still holds the compose project after its drop: volumes myapp_pgdata: …
```

A `down`, or a forced `up`, removed what it could, and a container or a volume of the compose project survived: something outside the compose project still holds it — a container of another project mounting the volume, say. The cause names the holder. A down keeps the interrupted-rollback marker and the restored layer tags; a forced up builds nothing. Stop or remove what holds it, then run the command again.

A network another container still uses never fails the command: it stays, and a notice names it.

## Named volume missing

```text
docker volume "myapp_pgdata" does not exist (bring the project up once to create it)
```

The project declares a named volume the daemon does not hold. arcave treats that as an error rather than a skip: an empty capture would silently replace live data at the next rollback.

```shell
docker compose up -d
```

## Anonymous volume's container gone

```text
no container for service "app" replica 1 in project "myapp" mounts "/data" (is the project created?)
```

An anonymous volume belongs to one replica and can only be reached through its container, and that container went away while the command ran: a `docker rm` or a `docker compose down` from another terminal. The savepoint is not committed. Bring the project back and run the command again:

```shell
docker compose up -d
```

A replica removed before the command is not an error. `savepoint create` captures the replicas that are left, warns `some replicas of this service are gone`, and lists the gap in [`detail.not_covered.replica_gaps`](output.md#detailnot_covered); a rollback brings back exactly those replicas. Run `docker compose up -d` first to capture every replica.

Consider making the mount a named volume: it is addressable directly, survives container removal, and is captured once however many services mount it.

## Savepoint committed, project not back

```text
savepoint … committed; bringing the project back
```

- **`… starting services: …`:** the services are stopped, paused, or unhealthy, or slower than [`compose.wait_timeout`](configuration.md#compose). Look at the project:

  ```shell
  docker compose ps
  ```

  ```text title="stdout"
  NAME         IMAGE         COMMAND                  SERVICE   CREATED          STATUS                             PORTS
  myapp-db-1   postgres:16   "docker-entrypoint.s…"   db        15 seconds ago   Up 10 seconds (health: starting)   5432/tcp
  ```

  `STATUS` names the service the wait ran out on: `health: starting` is one still inside its health check, `unhealthy` one that failed it. Fix an `unhealthy` service first; give a slow one more time:

  ```shell
  ARCAVE_COMPOSE_WAIT_TIMEOUT=5m arcave --log-level debug savepoint create retry
  ```

- **`… post-capture hook of app-1 failed: exit 1: <its last line of stderr>`:** the hook ran after the project was back and failed; whatever it was to undo (a maintenance switch, a lock) may still be on. Run it by hand with `docker exec`, then fix it. Set its `arcave.hook.post-capture.on-error: continue` if a failure should only warn.

## A hook failed

- **`pre-capture hook of db-1 failed: exit …`:** fix the hook; `--log-level debug` shows its output. Nothing was captured.
- **`pre-capture hook of db-1 failed: timed out after …`:** raise its `.timeout` or shorten the hook. It keeps running in the container.
- **`pre-capture hook of db-1 failed: exit 127` or `126`:** the command is not in the image, or not executable.
- **`…; and 2 more hooks failed`:** the progress shows each failed `hook` step.
- **`… was paused: pre-capture hook skipped` (warning):** the replica was not running; it is captured as it was.
- **`… is not running: post-capture hook skipped` (warning):** the replica did not come back — see the start error beside it.

To take the savepoint despite a failing hook, set `arcave.hook.pre-capture.on-error: continue`, or `ARCAVE_CAPTURE_HOOKS_ON_ERROR=continue` for one run: the failure lands in `summary.notices`.

## Services never become healthy

**Symptom.** A savepoint reports a start failure, or a rollback replays itself, after about two minutes.

`compose.wait_timeout` elapsed before every service reported healthy. On a rollback that triggers the automatic replay, so a healthy-but-slow project is rolled back for the wrong reason.

```shell title="Raise the bound for one run"
ARCAVE_COMPOSE_WAIT_TIMEOUT=5m arcave rollback latest
```

```yaml title="Or for the project"
compose:
    wait_timeout: 5m
```

```shell title="See where it is stuck"
arcave --log-level debug rollback latest
```

In-flight steps — `Waiting`, `Starting`, `Creating`, image-pull progress — are logged at debug level. A service that declares no health check is considered up the moment its container starts, which is faster and worse. A one-shot service — a migration, a seed — that exits `0` counts as started, whether or not another service waits on it; one that exits otherwise fails the start at once, without waiting for the bound.

## A database needs recovery after a rollback

The grace period was probably too short when the savepoint was taken: arcave captures the volumes the moment the containers are down, so a container killed mid-shutdown is captured mid-shutdown — and that capture reported success, with a warning on stderr: `container <name> did not exit within <bound> and was killed`. The savepoint names it in `detail.not_covered.killed_containers` and, as a severe notice, in `summary.notices`.

The bound is `compose.stop_timeout`, raised by the longest `stop_grace_period` a service declares. Declare what the database needs on the service itself, or raise the floor for every service:

```yaml title="Give it room to close cleanly"
services:
  db:
    stop_grace_period: 60s
```

```yaml
compose:
    stop_timeout: 60s
```

Zero means "unset" and the default applies, so an immediate kill is spelled `1s`, not `0`.

## Savepoint carries no compose spec

```text
savepoint carries no compose spec
```

The project is rebuilt from the compose spec the savepoint recorded, and savepoints taken before arcave recorded one carry none. Their volume data is still on disk, but there is no supported path that puts it back. Take a fresh savepoint.

## Docker older than 25

```text
unsupported docker daemon: the daemon reports version 24.0.7; arcave needs Docker 25 or newer
```

`savepoint create` and `rollback` refuse the daemon before anything is stopped or loaded. The second form comes from the capture itself, on a daemon whose version arcave could not read:

Error: `unsupported image archive format`

Either way the daemon is a Docker older than 25: upgrade it — see [Docker 25 or newer, or Podman](requirements.md#docker-25-or-newer-or-podman). Podman is not affected: arcave exports through its own API.

## Daemon unreachable

```text
failed to connect to the docker API at unix:///var/run/docker.sock; check if the path is correct and if the daemon is running
Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?
permission denied while trying to connect to the docker API at unix:///var/run/docker.sock
```

Error: `failed to connect to the docker API`, `Cannot connect to the Docker daemon` or `permission denied while trying to connect to the docker API`

arcave reaches no daemon at the address it was given. The first: there is no socket at that path — the daemon is not running, or the path is wrong. The second: something is there but no daemon answers — a stale socket, or a TCP address with nothing behind it. The third: the socket is there and your user may not open it. `savepoint create`, `rollback`, `up`, `down` and `status` stop on it before they change anything; `gc` leaves what lives on the daemon unjudged and exits `1`.

Start the daemon, or point `DOCKER_HOST` or [`docker.host`](configuration.md#docker) at the one you use. On Podman this is the usual first error, since arcave does not read `CONTAINER_HOST`: see [Connecting to Podman](requirements.md#connecting-to-podman).

## Invalid capture label

```text
invalid capture policy label: arcave.capture="no" on service app: want true or false
```

An `arcave.*` label in the compose project is one arcave cannot act on: an unknown key, a value it does not accept, or a mount target the service does not mount. `savepoint create` refuses it before anything is stopped. Fix the label against [Capture labels](capture_labels.md) and recreate the containers with `docker compose up -d`, since arcave reads the labels off the running containers.

## Two volumes with one object id

```text
two volumes address the same object id
```

Two mounts flatten to the same [object id](internals.md#object-ids): `{app, /var/lib}` and `{app-var, /lib}` both render `volume-service-app-var-lib`. They would share one capture and overwrite each other, so arcave refuses instead. Rename a service, or move a mount path.

## `cdc` fails on a bind mount on macOS

With `snapshot.backend: cdc`, capturing a host bind mount fails with an I/O error on Docker Desktop for macOS: restic opens each source file with `O_NOATIME`, and VirtioFS answers with `EIO`.

* Make the mount a named volume — those live in the VM's own filesystem and are unaffected.
* Or switch Docker Desktop's file sharing to gRPC FUSE.
* Or use `snapshot.backend: fullcopy` for that project.

## `cdc` containers cannot reach arcave's restic server

This applies to `backends.cdc.transport: tcp` only. The default, `stdio`, reaches the repositories over the Docker API and opens no port; switching back to it is the fix for a remote `DOCKER_HOST`:

```yaml title="The default"
backends:
    cdc:
        transport: stdio
```

Under `tcp`, a restic container has to reach a server bound to your host loopback, and how it does that differs per platform.

```yaml title="Let arcave work it out"
backends:
    cdc:
        transport: tcp
        network_mode: auto
```

`auto` is the default and gives a native Linux daemon host networking, anything else the bridge and `container_host`. It reads a remote or rootless daemon as local, which is what `bridge` is for:

```yaml title="A remote or rootless daemon"
backends:
    cdc:
        transport: tcp
        network_mode: bridge
        container_host: docker-host.internal
```

For a remote daemon, `container_host` has to be a name that resolves **from inside the container** to the host running arcave.

## A custom restic image fails every `cdc` command

Under the default `backends.cdc.transport: stdio`, arcave copies a small shell script into each restic container and starts restic behind it, so the image in `backends.cdc.image` has to ship `/bin/sh`, `mkfifo` and `cat`, as the stock `restic/restic` image does. One without `/bin/sh` fails when its container starts, with `exec /run/arcave/stdio.sh: no such file or directory`; one without `mkfifo` exits with status 1 and `arcave-stdio: cannot make the FIFOs` among its output.

Build the image on one that carries a shell, or set `transport: tcp`, which runs the image's own entrypoint.

## Both docker.host and docker.context set

```text
docker.host and docker.context are mutually exclusive
```

Error: `docker.host and docker.context are mutually exclusive`

Both keys name a daemon. Keep the one you mean and delete the other from the [`docker`](configuration.md#docker) section.

## Errors by command

The compose provider's rows of each command's errors. Every one of them is raised before anything is stopped, unless it says otherwise.

### `arcave savepoint create`

- **`no containers found`:** bring the compose project up once, or name another with `-p`.
- **`unsupported docker daemon`:** docker 25 or newer — see [Requirements](requirements.md).
- **`unsupported image archive format`:** the daemon is older than Docker 25 — see [Requirements](requirements.md).
- **`invalid capture policy label`:** fix the label — see [Capture labels](capture_labels.md#what-a-bad-label-does).
- **`docker volume "…" does not exist`:** bring the project up once to create it.
- **`no container for service "…" replica … mounts "…"`:** a replica's container was removed while the savepoint was being taken: `docker compose up -d`, then take it again.
- **`no stateful volumes found; nothing to capture`:** give the project a volume, or stop leaving every one out by label.
- **`two volumes address the same object id`:** rename one of the two.
- **`pre-capture hook of … failed`:** nothing was captured — see [A hook failed](#a-hook-failed).

### `arcave rollback`

- **`savepoint carries no compose spec`:** the savepoint predates recorded specs; roll back to a newer one.
- **`unsupported docker daemon`, `unsupported image archive format`:** docker 25 or newer — see [Requirements](requirements.md).
- **`restore the savepoint's writable layers`:** the daemon would not take a stored layer; check the daemon's disk and logs.
- **`image is neither in the savepoint nor in the daemon`:** pull or build the image, then roll back again.
- **`compose project is not running but its volumes survive`:** `compose.leftover_volumes` is `refuse`: remove the volumes, or set it to `overwrite`.

### `arcave up`

- **`the daemon holds the compose project already`:** use `arcave rollback`, or `--force` to drop it with no backup.
- **`savepoint carries no compose spec`:** use a newer savepoint.
- **`unsupported docker daemon`:** docker 25 or newer.
- **`the daemon still holds the compose project after its drop`:** something outside the project holds it — see [below](#daemon-still-holds-the-compose-project-after-the-drop).

### `arcave down`

- **`the environment was not deployed by arcave`:** use `docker compose down`, or `arcave down --force`.
- **`the daemon still holds the compose project after its drop`:** something outside the project holds it — see [below](#daemon-still-holds-the-compose-project-after-the-drop).

### `arcave gc`

With no daemon answering in 10 seconds, the `restored-layers` and `deduplicated-volumes` reports are `aborted`, the other kinds run, and gc exits `1` with `garbage collection was partial`. A wrong `docker.*` setting fails gc as it fails every command.
