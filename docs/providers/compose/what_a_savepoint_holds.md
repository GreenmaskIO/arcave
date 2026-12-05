---
title: What a savepoint holds
description: What a savepoint of a Docker Compose project holds — volumes, container filesystems, images and the compose spec — what it covers and leaves out, and how labels and config choose what is captured.
keywords: [arcave compose provider, savepoint contents, volumes, writable layer, images, compose spec, capture policy, docker compose]
---

# What a savepoint holds

A savepoint captures four things, and they never overlap.

**The volumes.** Every persistent mount in the project, addressed as a volume rather than as a mount path.

**The writable layer.** Every container's writable layer, committed as an image. `docker commit` excludes the contents of every mount by contract, so the layer capture sees exactly what the volume capture cannot: whatever a service wrote past all of its mounts — a file dropped in `/tmp`, a package installed at runtime, a config the entrypoint rewrote in place.

Data belongs in volumes. The layer capture is what keeps a compose project honest when it is not there.

**The images.** One copy of each distinct image a service's `image:` names, stored once for every savepoint and replica that uses it. An image arcave cannot get from the daemon is recorded with `"stored": false` and a warning; it never fails the savepoint.

**The compose spec.** `project.yaml`, the spec of the project as it was running, which a rollback rebuilds the project from.

With [`writable_layers.backend`](configuration.md#writable_layers) at its default, `dedupcopy`, layers are deduplicated: the data every savepoint shares, such as the image a layer sits on, is stored once. In the savepoint's `detail`, `writable_layers[].size_bytes` is the committed image's size and `writable_layers[].stored_bytes` is what the capture actually added; `images[]` carries the same two numbers for each image, and `summary.units` sums them per kind. `fullcopy` stores each layer whole instead.

## What a savepoint covers

The unit of backup is the **volume**, not the mount:

* **Every named volume the daemon reports for the project** — including ones no service mounts, and including `external: true` volumes that some service does mount.
* **Every bind mount**, one unit per service and target.
* **Every anonymous volume**, one unit per replica: each replica has its own.
* A named volume that three services mount is **one** unit, captured once.

Mounts that are not persistent data are skipped, and each skip is reported with its reason: `tmpfs`, `npipe`, `image`, `cluster`, `unknown_type`, and `inherited_from_outside` for a mount a service takes through `volumes_from` from a container outside the project. A mount inherited from another service of the project is captured once, as its source's.

The savepoint's `detail.not_covered` lists everything it does not hold: `mounts` (each with its `reason`), `services_without_volumes`, `killed_containers` — the containers the stop had to kill — `replica_gaps`, `unresolved_images`, the `writable_layers` and `images` a label left out, and `failed_hooks` — the `pre-capture` hooks that failed and were let through. It is absent when the savepoint holds everything. Each entry is also spelled out in `summary.notices`; once a rollback deployed the savepoint, [`arcave status`](../../reference/cli/status.md) says what it did not put back.

A volume is addressed directly — a named volume by its Docker name, a bind mount by its host path — and read and written through a throwaway container of arcave's own. The project's containers need only *exist*; they do not need to be running.

The one exception is an **anonymous volume**. Its Docker name is generated per container, so arcave has to ask the daemon through that service's container, and a capture fails if the container is gone.

:::warning
A named volume the project declares but the daemon does not have is an **error**, not a skip. An empty capture would silently wipe live data at the next rollback. Bring the project up once (`docker compose up`) so the volumes it declares actually exist.
:::

An external volume that nothing mounts is invisible to arcave: it reads the running project, and only compose's own volumes carry the project label that would reveal it.

Volume data is moved one of two ways, chosen by [`snapshot.backend`](configuration.md#snapshot). `fullcopy` streams each mount through the Docker API. `cdc` writes only the chunks that changed since the last savepoint, so the second savepoint of a project costs a fraction of the first, and a rollback rewrites less.

## What you choose to capture

By default a savepoint takes all of the above. `arcave.*` labels in your compose file change that per service or per volume: leave a service, a mount, a writable layer or an image out, or pick the backend a volume is captured with. The [`capture`](configuration.md#capture) keys in `.arcave/config.yaml` set the defaults per kind — writable layers, images, named, bind and anonymous volumes — so you can steer a running project without recreating it. The most specific setting wins: a named volume's own label, then the service's, then the config. A mount left out this way is reported in `detail.not_covered.mounts` with the reason `excluded`.

A label arcave cannot read fails `savepoint create` before anything is stopped. A rollback restores what the savepoint holds, whatever the labels say now; an anonymous volume the savepoint left out comes back empty. [Capture labels](capture_labels.md) has every label.

## Limits

### Some volumes are captured differently than you might expect

* **`subpath:` mounts.** The whole volume is captured and restored, not only the subdirectory a service mounts.
* **Anonymous volumes.** They can only be reached through their container. If the container was removed, the capture fails. A named volume doesn't have this problem.
* **Unmounted external volumes.** An `external: true` volume that no service mounts isn't captured.

### A savepoint holds only what its labels and config let it

[Capture labels](capture_labels.md) and the config's [`capture`](configuration.md#capture) section can leave volumes, container files and images out of a savepoint. A rollback can't put back what was left out: an excluded anonymous volume comes back empty, and an excluded named volume or bind keeps what it holds at the time. The savepoint lists what it left out in `detail.not_covered`, and [`arcave status`](../../reference/cli/status.md) of its deployment says what the rollback did not put back.

A rollback doesn't load the images a savepoint stored back into Docker. A service whose container files were left out is rebuilt from its `image:`, so that image must still be in Docker or in a registry. If it is in neither, the rollback is refused before anything stops.
