---
title: Requirements
description: What the compose provider needs — Docker 25 or newer or Podman, a compose project the daemon knows, nothing else to install — how to connect to Podman, and the engines arcave is tested on.
keywords: [arcave requirements, Docker 25, Podman, container engines, docker compose]
---

# Requirements

## Docker 25 or newer, or Podman

arcave captures each container's writable layer by committing it and exporting it, and it stores the export split by content — which needs the OCI layout `docker save` writes from Docker 25 onward. An older daemon exports a shape whose members carry no digest, so `savepoint create` and `rollback` refuse it before they stop or load anything:

```text
unsupported docker daemon: the daemon reports version 24.0.7; arcave needs Docker 25 or newer
```

`rollback` reports it after `prepare: `. `savepoint list`, `savepoint remove` and the `session` commands touch no image and keep working. A daemon whose version cannot be read is let through with a warning, and the capture itself still refuses an archive of the old shape:

Error: `unsupported image archive format`

Podman, which names itself in `docker version`, is not held to Docker's floor: arcave commits and exports through Podman's own API, which writes the OCI layout, and reads a volume through a `tar` of its own, which keeps the owners Podman's archive API would rewrite to the container's user. Volumes, writable layers and images are all captured. A Podman daemon that reports no version is refused, since requests to its own API name it. A Podman daemon behind TLS is reached as a Docker one is: see [Podman behind TLS](#podman-behind-tls).

The daemon must also be **reachable** for `savepoint create`, `rollback`, `up`, `down` and `status`; `gc` without it leaves what lives on the daemon unjudged. `init`, `savepoint list`, `savepoint remove` and the `session` commands reach no daemon. `savepoint create`, `rollback` and `up` contact it while they wire themselves up, before any workflow starts, and ask which engine it is; `down` reads and removes alike on every engine and asks nothing.

Error: `failed to connect to the docker API`, `Cannot connect to the Docker daemon` — see [Daemon unreachable](troubleshooting.md#daemon-unreachable)

Which daemon, and how to reach it, is the [`docker` config section](configuration.md#docker); left empty, it reads `DOCKER_HOST` and friends.

The `cdc` backend has requirements of its own: [For the `cdc` backend only](backends.md#for-the-cdc-backend-only).

## A compose project the Docker daemon knows

arcave reads the **running project** from the daemon by the labels compose stamps on what it creates. It never opens a compose file — a file that has moved, been edited or been generated changes nothing.

`savepoint create` needs the project's containers. `docker compose stop` is fine: stopped containers still describe the project. `docker compose down` is not — it removes the containers, and with them everything arcave knows about the project:

Error: `no containers found`

`rollback` does not need them: the savepoint carries the spec it rebuilds the project from, so a project never started, or taken down, is rolled back too. Named volumes such a project left behind are overwritten, or refused under [`compose.leftover_volumes: refuse`](configuration.md#compose).

Named volumes the project declares have to exist in the daemon too. A capture that finds one missing is an error rather than a skip, because an empty capture would silently replace live data at the next rollback:

```text
docker volume "myapp_pgdata" does not exist (bring the project up once to create it)
```

One `docker compose up -d` answers both for `savepoint create`.

## There is nothing else to install

* **Not the `docker` CLI, and not the compose plugin.** arcave speaks to the daemon itself and drives compose itself. A machine with a daemon and the arcave binary is a complete installation. arcave carries compose 5.7.
* **Not a particular filesystem.** No ZFS, no btrfs, no reflink support, no copy-on-write anything. arcave gets cheap repeat savepoints from deduplication and incremental capture, which work on an ordinary directory on an ordinary disk.
* **Not a reconfigured daemon.** No storage driver to choose, no experimental features, no privileges beyond what talking to the daemon already takes.
* **Nothing to write per database.** arcave stops the services and captures the volumes at rest, so a capture needs no engine-specific hook or quiescing script of your own.

## Connecting to Podman

arcave reaches Podman through its Docker-compatible socket, named by `DOCKER_HOST` or `docker.host`. It does not read `CONTAINER_HOST` or `podman system connection`, so with neither set it looks for Docker's socket and fails as above.

On Linux, rootless:

```bash
systemctl --user enable --now podman.socket
export DOCKER_HOST=unix://$XDG_RUNTIME_DIR/podman/podman.sock
```

On Linux, rootful, the socket is `unix:///run/podman/podman.sock`, enabled with `sudo systemctl enable --now podman.socket`.

On macOS, `podman machine start` prints the `DOCKER_HOST` to export when it does not serve Docker's default socket.

Without systemd, start the service with no idle timeout, since one that exits while idle can cut a rollback short:

```bash
podman system service --time 0
```

### Podman behind TLS

Podman's API service terminates TLS itself; `--tls-client-ca` also requires a client certificate:

```bash
podman system service --time 0 --tls-cert server.pem --tls-key server-key.pem \
  --tls-client-ca ca.pem tcp://0.0.0.0:8443
```

Point arcave at it as at a Docker daemon behind TLS: the [`docker` section](configuration.md#docker), a Docker context, or `DOCKER_HOST` with `DOCKER_TLS_VERIFY` and `DOCKER_CERT_PATH`. Podman's own API is reached over the same connection and certificates. Name the daemon `tcp://`: a context's `http://` or `https://` host is refused, since the Docker client cannot attach to a container over one.

arcave is tested on projects brought up by `docker compose` through this socket. `podman compose` is a wrapper that runs `docker-compose` when it is installed and `podman-compose` otherwise; `podman-compose` itself has not been tested, and neither has `DOCKER_HOST=ssh://` to a Podman host.

## Container engines

Tested on macOS arm64, 2026-11-02, with arcave's integration suites and a smoke of the built binary
(savepoint, change, rollback, compare, gc) over each transport.

| Engine | Version | `fullcopy` | `cdc`, `stdio` | `cdc`, `tcp` | Notes |
|---|---|---|---|---|---|
| Docker Desktop | Engine 29.8.2 | ✅ | ✅ | ✅ | |
| Docker Engine on Linux | 29.8.2, in Docker Desktop's VM | ✅ | ✅ | ✅ | `network_mode: auto` picks the host network |
| Docker Engine, rootless | 29.6.2, Ubuntu 26.04 in Lima | ✅ | ✅ | ✅ | |
| Colima | 0.10.3, dockerd 29.5.2 | ✅ | ✅ | ✅ | |
| OrbStack | 2.2.5, Engine 29.8.2 | ✅ | ✅ | ✅ | |
| Podman, rootless and rootful | 6.1.4 | ✅ | ✅ | ✅ | retested 2026-11-03 on `podman machine`, behind TLS and mutual TLS 2026-11-06, older versions not tested; what Podman does not store — `sysctls`, a fixed address, `domainname` — is not put back: see [Some compose settings do not survive a rollback](rollback_and_deployment.md#some-compose-settings-do-not-survive-a-rollback) |

Speed of a first backup and a full restore of 1 GiB, in seconds — `stdio` against `tcp`. `stdio` is bound by
how fast the engine streams a `docker exec`, `tcp` by its network. The Podman rows measure the transport only:

| Engine | backup, `stdio` / `tcp` | restore, `stdio` / `tcp` |
|---|---|---|
| Docker Desktop | 5.5 / 2.5 | 7.2 / 1.8 |
| Docker Engine on Linux | 8.1 / 3.1 | 8.5 / 1.6 |
| Docker Engine, rootless | 5.0 / 5.6 | 5.3 / 8.0 |
| Colima | 5.0 / 3.7 | 4.5 / 4.6 |
| OrbStack | 3.5 / 3.0 | 3.2 / 1.5 |
| Podman, rootless | 6.4 / 4.7 | 10.0 / 9.2 |
| Podman, rootful | 6.1 / 3.8 | 11.2 / 9.5 |

## Limits

### Podman's image blobs are keyed by their compressed digest

On Podman, arcave stores an image's layers as the compressed blobs Podman exports, and deduplicates them by that digest. A Podman release that compresses differently writes them again once; nothing is lost, the image id stays the same.
