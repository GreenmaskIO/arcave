---
title: Images and container layers
description: How a savepoint of a Docker Compose project stores the image each service runs on and each container's writable layer — committed, deduplicated in the store — which labels and keys steer it, and what a rollback puts back.
keywords: [arcave images, writable layer, docker commit, dedupcopy, deduplication, container filesystem, docker compose]
---

# Images and container layers

A container is an image and a writable layer over it. A savepoint holds both, apart from the [volumes](backends.md): the image so a rollback does not depend on a registry, the layer so what a service wrote outside its volumes comes back.

```mermaid
flowchart LR
    subgraph daemon["On the daemon"]
        direction TB
        c1["db-1<br/>writable layer"]
        c2["db-2<br/>writable layer"]
        image["postgres:16<br/>the image"]
        c1 --- image
        c2 --- image
    end
    subgraph store["In your storage"]
        direction TB
        own1["savepoint A<br/>layer metadata"]
        own2["savepoint B<br/>layer metadata"]
        blobs[("Shared blobs<br/>each image and layer blob once")]
        own1 --> blobs
        own2 --> blobs
    end
    c1 -- "commit" --> own1
    c2 -- "commit" --> own1
    image -- "once" --> blobs
```

## The image

A savepoint stores one copy of each distinct image a service's `image:` names, for every savepoint and replica that uses it. Images are always stored deduplicated: the second savepoint of a project writes no image bytes the first one wrote.

An image arcave cannot get from the daemon is recorded with `"stored": false` and a warning; it never fails the savepoint.

| Setting | What it decides |
|---|---|
| [`arcave.image.capture`](capture_labels.md#the-labels) on a service | Whether the bytes of that service's image are stored. |
| [`capture.images`](configuration.md#capture) | The same, for every service no label names. |

## The writable layer

Every container's writable layer is committed as an image, one per replica. `docker commit` excludes the contents of every mount, so the layer holds exactly what the volumes do not: a file dropped in `/tmp`, a package installed at runtime, a config the entrypoint rewrote in place.

How a committed layer is stored is its backend's to say:

| Backend | How it stores a layer |
|---|---|
| `dedupcopy` (default) | Split into the blob store every savepoint of the compose project shares. The image a layer sits on, and anything else savepoints share, is written once. |
| `fullcopy` | Whole, as one archive per layer per savepoint. Shares nothing. |

In a savepoint's `detail`, `writable_layers[].size_bytes` is the committed image's size and `stored_bytes` is what the capture actually added; `images[]` carries the same two numbers. See [Output](output.md#detailwritable_layers).

| Setting | What it decides |
|---|---|
| [`arcave.writable-layer.capture`](capture_labels.md#the-labels) on a service | Whether the layers of that service's containers are captured. |
| [`arcave.writable-layer.backend`](capture_labels.md#the-labels) on a service | `dedupcopy` or `fullcopy` for that service. |
| [`capture.writable_layers`](configuration.md#capture) | Whether layers are captured, for every service no label names. |
| [`writable_layers.backend`](configuration.md#writable_layers) | The backend of a **new** savepoint. A rollback reads each layer back the way its record says it was stored. |

## What a rollback puts back

A service whose writable layer the savepoint holds comes back on that layer, so on the build the savepoint was taken on. Its container runs on an `arcave/…:sp-<savepoint id>` image tag rather than on the image its compose file names; see [Rollback and deployment](rollback_and_deployment.md).

A service whose layer was left out is created from what its `image:` names at the time of the rollback: the data goes back, the code stays. That image must be in Docker or in a registry, or the rollback is refused before anything stops.

[A service you rebuild](what_a_savepoint_holds.md#a-service-you-rebuild) has what happens when `docker build` moves a tag between a savepoint and a rollback.

## Where the bytes live, and what frees them

The shared blobs belong to one compose project inside one session: nothing is shared across sessions. `savepoint remove` frees a savepoint's own directory and leaves the shared blobs alone; [`arcave gc`](../../reference/cli/gc.md) deletes the blobs and images no savepoint uses any more. See [Shared blobs](internals.md#shared-blobs).

## Related docs

* [What a savepoint holds](what_a_savepoint_holds.md) — the four parts of a savepoint.
* [Volume backends](backends.md) — how the volumes are captured.
* [Capture labels](capture_labels.md) — every label.
