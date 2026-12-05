---
title: Backends
description: How arcave moves and stores savepoint data — fullcopy and cdc for volumes, dedupcopy for container filesystems — which one suits how often you take a savepoint, and what cdc needs.
keywords: [arcave backends, fullcopy, cdc, dedupcopy, incremental capture, restic, docker compose]
---

# Backends

## Snapshot backend

A **snapshot backend** owns the read-and-write pipeline for one volume. arcave ships two:

| Backend | How it captures |
|---|---|
| `fullcopy` | One archive per volume per savepoint, streamed through the Docker engine and zstd-compressed. Simple, portable, and every savepoint costs full size, compressed. |
| `cdc` | Content-defined chunking into a per-volume restic repository that outlives any one savepoint. Only changed chunks are written. |

`snapshot.backend` in the config says which backend a **new** savepoint uses, and an `arcave.*` label can pick another one per volume. A rollback reads the backend out of the record it is restoring, so changing the setting never orphans an existing savepoint. See [Configuration](configuration.md#snapshot).

Writable layers have a backend of their own, [`writable_layers.backend`](configuration.md#writable_layers): `dedupcopy`, the default, stores the layer data every savepoint shares once; `fullcopy` stores each layer whole.

## For the `cdc` backend only

[`snapshot.backend: cdc`](configuration.md#snapshot) pulls and runs `restic/restic:0.19.1` in one-shot containers, so the daemon needs to be able to pull it. By default arcave reaches those containers' repositories over the Docker API itself, so nothing else is needed — a remote `DOCKER_HOST` included. That default is verified on Docker Engine and Docker Desktop; for other engines see the [support matrix](requirements.md#container-engines). `backends.cdc.transport: tcp` is the alternative wherever the default does not run.

A custom `backends.cdc.image` needs a shell under the default transport — `/bin/sh`, `mkfifo` and `cat`; the stock image has them. See [`backends.cdc`](configuration.md#backendscdc).

Under `transport: tcp` the containers need to reach a loopback port on your host instead. `network_mode: auto` works that out per platform; a remote or rootless daemon needs `network_mode: bridge` and a `container_host` that resolves from inside a container.

`fullcopy`, the default, needs nothing beyond Docker.

## Limits

### `cdc` and host bind mounts on macOS

On Docker Desktop for macOS with VirtioFS file sharing, the `cdc` backend can fail on a host bind mount (VirtioFS returns `EIO`). Named volumes are fine. Use a named volume, switch Docker Desktop's file sharing to gRPC FUSE, or use `fullcopy` for that project.

## Related docs

* [Configuration](configuration.md#snapshot) — the `snapshot`, `writable_layers` and `backends` keys.
* [Capture labels](capture_labels.md) — picking a backend per volume.
