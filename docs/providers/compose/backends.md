---
title: Volume backends
description: How arcave moves and stores savepoint data — fullcopy and cdc for volumes, dedupcopy for container filesystems — which one suits how often you take a savepoint, and what cdc needs.
keywords: [arcave backends, fullcopy, cdc, dedupcopy, incremental capture, restic, docker compose]
---

# Volume backends

A volume backend is how the data of one volume is stored at a savepoint and written back at a rollback. arcave ships two.

| Backend | A savepoint writes | A rollback writes back | Needs |
|---|---|---|---|
| `fullcopy` (default) | The whole volume, as one zstd-compressed archive. | The whole volume. | Nothing beyond Docker. |
| `cdc` | Only the chunks that changed since the last savepoint. | Only the chunks that differ from the savepoint. | Pulls and runs `restic/restic` containers. |

Take `fullcopy` for a small volume or an occasional savepoint. Take `cdc` when the volume is large and you save often: a savepoint then costs what changed, not what the volume holds.

## What a savepoint writes

A service does not rewrite its files whole. Postgres changes a few pages of a table's file; the rest of the file stays as it was. `cdc` cuts every file into chunks, around a megabyte each, and keeps each distinct chunk once, so a savepoint writes only the chunks that are new.

![One volume at three savepoints. fullcopy writes all twelve chunks at every savepoint, thirty-six in all; cdc writes twelve at the first and only the changed two and one at the next, fifteen in all.](../../assets/volume-backends-on-light.svg)

`fullcopy` has no memory of the savepoint before: every savepoint is a complete archive of the volume, and removing one frees exactly its own bytes.

`cdc` keeps one [restic](https://restic.net) repository per volume, beside the savepoints rather than inside one. A savepoint is a list of chunks in it. Removing a savepoint frees nothing by itself; [`arcave gc`](../../reference/cli/gc.md) drops the chunks no savepoint lists any more. See [cdc repositories](internals.md#cdc-repositories).

## What a rollback writes back

The same holds in the other direction. A `fullcopy` rollback clears the volume and unpacks the archive. A `cdc` rollback reads the volume as it stands, compares it with the savepoint chunk by chunk, and writes back only the chunks that differ.

![The volume stands at after-seed and is rolled back to baseline. fullcopy writes all twelve chunks back; cdc writes back the three that differ and leaves the other nine as they are.](../../assets/volume-rollback-on-light.svg)

That is `backends.cdc.restore_mode: incremental`, the default. `wipe` clears the volume and writes it back whole, as `fullcopy` does. See [`backends.cdc`](configuration.md#backendscdc).

## Choosing a backend

| Where | What it sets |
|---|---|
| [`snapshot.backend`](configuration.md#snapshot) in `.arcave/config.yaml` | The backend of every volume no label names. `fullcopy` unless set. |
| [`arcave.backend`](capture_labels.md#the-labels) on a named volume | The backend of that volume. |
| [`arcave.mounts.fullcopy`, `arcave.mounts.cdc`](capture_labels.md#the-labels) on a service | The backend of the mounts listed. |
| [`arcave.volume.backend`](capture_labels.md#the-labels) on a service | The backend of the service's binds and anonymous volumes. |

The choice applies to **new** savepoints. A rollback reads the backend out of the record it is restoring, so changing the setting never orphans an existing savepoint: switch to `cdc` today and still roll back to last week's `fullcopy` savepoints.

A volume backend captures volumes only. Images and containers' writable layers are stored their own way: see [Images and container layers](images_and_layers.md).

## For the `cdc` backend only

[`snapshot.backend: cdc`](configuration.md#snapshot) pulls and runs `restic/restic:0.19.1` in one-shot containers, so the daemon needs to be able to pull it. By default arcave reaches those containers' repositories over the Docker API itself, so nothing else is needed — a remote `DOCKER_HOST` included. That default is verified on Docker Engine and Docker Desktop; for other engines see the [support matrix](requirements.md#container-engines). `backends.cdc.transport: tcp` is the alternative wherever the default does not run.

A custom `backends.cdc.image` needs a shell — `/bin/sh`, `cat` and `sleep`, and `mkfifo` under the default transport; the stock image has them. See [`backends.cdc`](configuration.md#backendscdc).

Under `transport: tcp` the containers need to reach a loopback port on your host instead. `network_mode: auto` works that out per platform; a remote or rootless daemon needs `network_mode: bridge` and a `container_host` that resolves from inside a container.

`fullcopy`, the default, needs nothing beyond Docker.

## Limits

### `cdc` and host bind mounts on macOS

On Docker Desktop for macOS with VirtioFS file sharing, the `cdc` backend can fail on a host bind mount (VirtioFS returns `EIO`). Named volumes are fine. Use a named volume, switch Docker Desktop's file sharing to gRPC FUSE, or use `fullcopy` for that project.

## Related docs

* [Configuration](configuration.md#snapshot) — the `snapshot`, `writable_layers` and `backends` keys.
* [Capture labels](capture_labels.md) — picking a backend per volume.
* [Images and container layers](images_and_layers.md) — what is not a volume.
