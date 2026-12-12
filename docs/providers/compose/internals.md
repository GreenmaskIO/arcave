---
title: Compose provider storage and gc
description: How the compose provider names and shares what it stores — object ids, shared blobs, cdc repositories — and how gc finds and deletes the compose provider's garbage.
keywords: [arcave internals, compose provider, object id, shared blobs, restic, gc, garbage collection]
---

# Compose provider storage and gc

## A savepoint's directory

```text
<compose-project root>/
  019e843e-1650-7000-8000-000000000000/                                  a savepoint, named by its id
    savepoint.json                             the record — written last, and it is the commit
    project.yaml                               the compose spec the project was captured under
    heartbeat.json                             the state of the capture that wrote the tree
    volume-named-myapp_pgdata/
      data.tar.zst                             a fullcopy capture of one volume, zstd; data.tar under compression: none
    images/app/replicas/1/                     one container's writable layer, dedupcopy
      index.json                               verbatim from the image archive
      manifest.json                            verbatim from the image archive
      oci-layout                               verbatim from the image archive
      image.json                               what to rebuild the layer from — written last
    images/worker/replicas/1/                  one container's writable layer, fullcopy
      image.tar                                the whole image archive
      image.json                               written last
  019e8488-3ac8-7000-8000-000000000000/                                  the next savepoint
  shared/oci/blobs/sha256/<digest>             the image blobs every savepoint here shares
  shared/oci/images/sha256/<hex>/              one image a service runs on, keyed by its id
  restic/volume-named-myapp_pgdata/            one cdc repository per volume
```

A savepoint id is a canonical UUID, so a directory that is not one is never mistaken for a savepoint, and `shared/` and `restic/` cannot collide with a savepoint of any age.

## Moving a savepoint

Everything about one savepoint is under its own directory, except the blobs and images it shares and its cdc repositories. Copying a whole compose project's store root — savepoint directories, `shared/` and `restic/` together — moves every savepoint in it, and arcave finds them again as soon as the storage path, `project.name` and `-p` point at the same three segments. In an [encrypted](../../reference/configuration.md#encryption) store, copy `encryption.json` along with it: the objects open only with the key of the arcave project that wrote them, which is in your config, not in the store.

## Object ids

Each volume in a savepoint is named by its `object_id`, in the output, in the logs and in the store. It says which volume it is:

| Object id | Volume |
|---|---|
| `volume-named-myapp_pgdata` | The named volume `myapp_pgdata`, whichever services mount it. |
| `volume-service-app-app-src` | The bind mount at `/app/src` of service `app`, shared by its replicas. |
| `volume-anon-redis-1-data` | The anonymous volume at `/data` of `redis` replica 1 — each replica has its own. |

The slashes of a mount target become dashes.

## Shared blobs

Under the default [`writable_layers.backend: dedupcopy`](configuration.md#writable_layers), a container's writable layer is committed as an image and split as it is stored: every blob goes to `shared/oci/blobs/sha256/` under the digest its own name already carries, and only the archive's small metadata stays with the savepoint. The base layer a compose project's every savepoint carries is therefore written once, and `stored_bytes` against `size_bytes` in the record is where you see it.

The images services run on — `postgres:16`, say — are kept the same way, always: each one's metadata under `shared/oci/images/sha256/<hex>/`, named by its image id, and its blobs in the same blob store. An image is written once for every savepoint and replica naming it, and a layer's `stored_bytes` is what it adds over that image. Under `writable_layers.backend: fullcopy` a layer is stored whole, as `image.tar`, and shares nothing.

The blob store is shared by every savepoint of one **compose project**, inside the session root. That keeps a session self-contained and dying whole, at the price of no sharing across sessions or compose projects.

`savepoint remove` frees the savepoint's own directory and leaves the shared store alone, so removing every savepoint of a compose project frees no image bytes by itself. [`arcave gc`](../../reference/cli/gc.md) deletes the blobs and images no savepoint uses any more; an unused image's blobs go on the run after the image itself — see [gc frees space in more than one run](#gc-frees-space-in-more-than-one-run).

## cdc repositories

The [`cdc` backend](configuration.md#snapshot) keeps one restic repository per volume under `restic/<object-id>/`, beside the savepoint directories rather than inside any one of them: a repository outlives every savepoint that wrote into it, which is what makes the second capture an increment. It dies with the session, and cannot be shared across sessions. `savepoint remove` leaves a savepoint's snapshots in it; [`arcave gc`](../../reference/cli/gc.md) forgets them and prunes the data no other snapshot holds.

## Encryption

[Encryption](../../concepts/storage.md#encryption-hides-contents-not-shape) does not hide volume object ids (`volume-named-myapp_pgdata`), image digests and restic pack names, nor the images in the Docker daemon — a writable layer holding a secret is encrypted in the store, not in the daemon. Restic's repositories go through the same layer; restic's own password stays the fixed one it has on a plain store.

## The head marker

arcave remembers which savepoint a compose project's environment stands at in a **head marker** on the daemon: an empty `local` volume named `arcave-head-<compose project>-<uuid>`, whose `io.arcave.head.*` labels spell it out. It carries no compose label, so compose never sees it, and it holds no data.

| Label | Value |
|---|---|
| `arcave-project`, `compose-project` | Whose marker it is, and of which compose project. |
| `session-id`, `session-name`, `savepoint-id`, `savepoint-name` | Where the environment stands. |
| `operation` | What brought it there: `create`, `rollback`, `up` or `revert` (a failed rollback put its safety snapshot back). |
| `at` | When the marker was written. |
| `description` | What the volume is, for whoever finds it in `docker volume ls`. |

One marker stands per compose project. A `savepoint create` writes it once the savepoint is committed. A rollback and an `up` clear it before they replace anything and write it again over what they built; a rollback that failed and could not put its safety snapshot back leaves none. `arcave down` clears it.

The marker never fails a command. One that cannot be read, cleared or written is a warning, and a notice in the result of a rollback, an `up` or a `down`: the savepoint, the rollback or the down goes through, and only a parent is lost.

The marker is where a savepoint's [`parent`](../../reference/output.md#the-savepoint-record) comes from, and the only place: with no marker on the daemon the savepoint has none, whatever the containers' labels name. A marker another arcave project wrote names no parent here, nor one naming a session this arcave project's store does not hold — its `.arcave` removed and made anew, or the session removed.

Three places on the daemon answer three questions:

| Where | What it says |
|---|---|
| `io.arcave.deployment.*` on a container | Which savepoint the containers were built from. |
| `io.arcave.origin.*` on a network or named volume | Which build created it. |
| The head marker | Which savepoint the environment stands at now. |

arcave compares the marker with nothing. Whatever you do to the environment yourself — recreate a container, add or remove a volume, `docker compose down -v` and up again — the marker stands, and the next savepoint names it as its parent: that is the environment's history, and only arcave's own rollback, `up` and `down` move or clear the marker.

### Removing the head marker loses a link, not data

`docker volume prune -a`, `podman volume prune -a` and `podman system prune --volumes` delete the marker's volume, as a `docker volume rm` does. Nothing breaks: savepoints, rollbacks and data do not depend on it. The next savepoint is recorded without a parent, and becomes the head itself. A marker whose labels do not read is warned of and counts as none; the next `savepoint create`, rollback or `up` replaces it.

### What the head marker does not catch

- An arcave that died between committing a savepoint and writing the marker, or could not write it, leaves the earlier marker: the next savepoint names that one as its parent, skipping the savepoint in between.
- An arcave build older than the head marker rolls back without moving it. Run one arcave version against a daemon.
- A compose project taken down with `docker compose down` keeps its marker, an empty volume. `arcave down` removes it, as `docker volume rm` does.

## What gc looks at

gc looks for six kinds of data: `safety-snapshots`, which is arcave's — see [What gc looks at](../../concepts/garbage_collection.md#what-gc-looks-at) — and the five below. A savepoint's record is the root that keeps data alive; the data is what hangs off it.

| Kind | What it is | Garbage when |
|---|---|---|
| `savepoint-data` | A savepoint's own directory: its record, its compose spec, the volumes the `fullcopy` backend streamed, and its writable layers' archives and manifests. No other savepoint shares it. | The directory has no `savepoint.json`. A failed or interrupted create leaves one, and so does a remove. |
| `deduplicated-volumes` | A snapshot in a `cdc` backend's restic repository, which shares its data across savepoints, or data in a repository that no snapshot uses. | The savepoint the snapshot's `arcave-savepoint` tag names has no record. `savepoint remove` leaves a `cdc` savepoint's snapshots in place for gc to forget. A repository with no dead snapshot is pruned when restic's prune dry run says the prune would free something (`unpruned-data`): the data an earlier prune that was cut short left behind. |
| `image-layers` | The layers and configs of stored images, shared by writable layers and upstream images alike. | No manifest still stored lists it. |
| `upstream-images` | An image a service's `image:` names, stored once for every savepoint; its layers are `image-layers`. | No savepoint names it. |
| `restored-layers` | A writable layer a rollback restored into the Docker daemon, tagged `arcave/…:sp-<savepoint id>`. | No container uses it, by reference or by image, running or stopped. Only layers this arcave project committed for a compose project of the session are judged. |

Each report names its `data_kind` and the `collector` that found it: how arcave looks for that kind of data in its store, such as `restic-repositories` for `deduplicated-volumes`.

A dead savepoint's manifests hold no layer, so the layers only it lists are garbage in the same run. Every other manifest still in the store keeps its layers, including the manifest of an upstream image no savepoint names. Such a layer is skipped as `listed-by-unreferenced` and becomes garbage only once that image is gone. A manifest no savepoint names holds nothing when a capture would write it again: one that is missing, lists nothing, is torn, or names another image. Any other manifest that can't be read makes `image-layers` refuse to judge that compose project, because it might list any layer. The report lists it under `unreadable`, with the savepoint that names it when one does.

:::note[Freeing a safety snapshot takes two runs]
The run that retires a safety snapshot still read it as live, so it frees its record and its directory. What only it held, blobs in `image-layers`, images in `upstream-images` and restic snapshots in `deduplicated-volumes`, goes on the next run. The layers of such an image go on the run after that, as an unused image's always do.
:::

:::note[Freeing an image takes two runs]
An unused upstream image and its layers are not freed in the same run. The first run finds the image under `upstream-images` and holds its layers back as `listed-by-unreferenced`; the run after the image is removed finds the layers under `image-layers`. This is on purpose: a capture that finds an image's manifest intact reuses its layers without writing them, so a layer may only go once no manifest lists it.
:::

`deduplicated-volumes` asks restic, not the store's files: it lists each repository's snapshots and judges each by the savepoint its tag names. A snapshot whose savepoint has no record is dead, whether its directory is still in the store or gone. It takes no restic lock. A snapshot with no `arcave-savepoint` tag wasn't taken by arcave. It's counted under `unattributed` and never judged. A repository restic can't list is left unjudged as `backend-unreadable`, with restic's error. The other repositories are still judged. Any unjudged object makes the run partial.

A layer tag is matched by the labels its image carries: the arcave project and compose project the layer was committed under. A tag whose image carries neither, such as one committed by an earlier arcave version, is counted under `unattributed` and never judged. A tag of another compose project of the arcave project is counted under `other_compose_projects`: a gc of the session holding that compose project judges it. Remove a tag no session holds any more by hand.

The project lock keeps out a capture in the same project directory, and the session's lock one on any host sharing the store. Neither covers the Docker daemon, which every session and store on the machine shares: a rollback tags the layers it loads before it creates the containers that use them, so for that time the new tags are unused. gc takes the restored layer tags off one compose project at a time, under that compose project's lock on the daemon, which every rollback, up, down and savepoint create of it holds too, from any checkout or session. Under the lock it reads the tags and containers again: a tag a rollback loaded back since the report, or one a container uses, stays and fails its op. A compose project whose lock is not free within 60 seconds fails its tags, naming the holder, and the run is partial.

A session directory without `session.json`, which a failed fork leaves, belongs to no session, so gc doesn't report it. `arcave session list --all` lists it with its status, and `arcave session remove <id>` deletes it.

## How gc deletes

gc first looks with every collector, at the daemon and at every compose project, then picks the safety snapshots past the retention, and only then deletes what they found: the daemon's layer tags first, then one compose project after the other, then the retired safety snapshots. Every finding is made before anything is deleted: the `image-layers` finding is read off the very manifests deleting a tree or an image removes. Deletion runs in a fixed order:

1. `restored-layers`: each unused tag, taken off the daemon one at a time, never forced. The image goes with its last tag. A tag whose image a container was created from since gc found it is refused, even when another tag names the same image, and listed under `deletion.failed`.
2. In each compose project:
   1. `savepoint-data`: each dead savepoint's directory, whole.
   2. `upstream-images`: each unused image's directory, its manifest first. A deletion cut short then leaves no manifest that a capture would take for the image stored; the next gc deletes what is left of the directory.
   3. `image-layers`: each blob, one at a time.
   4. `deduplicated-volumes`: one restic run per repository, up to `common.concurrency` repositories at once. gc clears the repository's stale locks, then runs `restic forget <snapshots> --prune`, or `restic prune` for a repository with nothing to forget. Either takes restic's own lock. A repository whose run fails fails each of its ops.
3. `safety-snapshots`: see [How gc deletes](../../concepts/garbage_collection.md#how-gc-deletes).

Because a layer an image lists is held back as `listed-by-unreferenced` until the image is gone, the layers of an image gc deletes go on the next run. Run `arcave gc` twice to free an unused image whole.

A prune that is cut short after restic has forgotten the snapshots leaves their data in the repository: the next gc finds no dead snapshot there, so it runs no prune. See [gc frees space in more than one run](#gc-frees-space-in-more-than-one-run).

:::caution[Don't delete on a store another machine writes to]
On a store several machines share, the session's lock can, rarely, let a capture on another machine run while gc deletes: the lock is taken by writing and reading back, with no write-if-absent. gc could then delete a blob that capture has just reused. Run `arcave gc` without `--dry-run` only while no other machine works in the session. See [gc on a shared store](../../concepts/garbage_collection.md#gc-on-a-shared-store).
:::

gc refuses to delete in the session of a standing [inflight marker](../../internals/guarantees.md#the-interrupted-rollback-marker); a `--dry-run` runs, and so does a gc that cannot read the marker. That rollback's safety snapshot is the newest of its compose project, so `gc.safety_snapshots.retain_recent`, one by default, keeps it; under `0` a gc that cannot read the marker retires it, and the way back is gone — see [The way back from an interrupted rollback is gone](../../reference/interrupted_rollback.md#the-way-back-from-an-interrupted-rollback-is-gone). [`arcave status`](../../reference/cli/status.md) shows a standing rollback.

## gc's report

Only `restored-layers` and `deduplicated-volumes` need the Docker daemon: the second runs restic in it. A `restored-layers` report has no `compose_project`: it covers the daemon. An op's `action` is what deleting its target takes: `delete-tree` (a savepoint's directory), `delete-savepoint` (a safety snapshot, its record first), `delete-image` (a stored image, its manifest first), `delete-object` (a blob), `forget` (a `cdc` snapshot, or a `cdc` repository to prune) or `untag` (a restored layer's tag).

| Field | Meaning |
|---|---|
| `deletion.reclaimed` | What a deletion freed beyond its ops' own sizes: each `cdc` repository pruned, as `target`, with the `bytes` restic's prune reports, `null` when it printed none. A forgotten snapshot's own `bytes` under `deletion.deleted` is `0`. Left out when there is none. |

An op's `savepoint` names the dead savepoint whose removal alone frees the target: its tree, each blob that only its manifests list, and each `cdc` snapshot its capture took. `savepoints` adds up those ops per dead savepoint, across kinds. A stored image is never attributed: what a capture meant to reference with it is lost with the capture.

A `deduplicated-volumes` op is a `forget` of one snapshot, and its `bytes` is `null`: a snapshot shares its data, so only a prune of the whole repository can say what forgetting it frees. gc asks restic for that estimate, without changing anything, once per repository: for the dead snapshots of one that holds any, else for a prune alone, which becomes a `forget` op targeting the repository when it would free anything. `detail.estimates` lists each repository, the snapshots it would forget (none for a prune alone), and `freed_bytes`: the total restic's prune dry run reports. It is rounded the way restic prints it, to three decimals of its unit. The report's `summary.bytes` adds up the estimates. A dead savepoint's `bytes` under `savepoints` is `null` when it has `cdc` snapshots, because the estimate is per repository, not per savepoint.

`bytes` is `null` when gc can't say how much would be freed:

* an estimate restic didn't give: `freed_bytes` is `null`, and so is the report's `summary.bytes`;
* a `restored-layers` tag: the image may share layers with other images, so what untagging it frees is never known;
* a retired `safety-snapshots` savepoint: what it holds is shared with other savepoints, and what only it held goes on the next run.

`total.bytes_complete` is then `false`.

A target is relative to the compose project's directory in the store. A `restored-layers` target is the tag itself.

```json title="arcave gc, stdout (trimmed)"
{
  "dry_run": false,
  "session": "019e83f0-2b10-7000-8000-000000000000",
  "reports": [
    {
      "data_kind": "restored-layers",
      "collector": "docker-layer-tags",
      "summary": {
        "found": 2,
        "bytes": null,
        "skipped": 0,
        "unjudged": 0
      },
      "detail": {
        "ops": [
          {
            "action": "untag",
            "target": "arcave/myapp-app-1-myapp-latest:sp-019e843e-1650-7000-8000-000000000000",
            "bytes": null,
            "reason": "unused-tag"
          },
          {
            "action": "untag",
            "target": "arcave/myapp-db-1-postgres-16:sp-019e843e-1650-7000-8000-000000000000",
            "bytes": null,
            "reason": "unused-tag"
          }
        ],
        "in_use": 2,
        "unattributed": 21,
        "other_compose_projects": 0
      },
      "deletion": {
        "deleted": [
          { "target": "arcave/myapp-app-1-myapp-latest:sp-019e843e-1650-7000-8000-000000000000", "bytes": null },
          { "target": "arcave/myapp-db-1-postgres-16:sp-019e843e-1650-7000-8000-000000000000", "bytes": null }
        ],
        "not_run": 0
      }
    },
    {
      "data_kind": "image-layers",
      "collector": "oci-blobs",
      "compose_project": "myapp",
      "summary": {
        "found": 5,
        "bytes": 52454335,
        "skipped": 0,
        "unjudged": 0
      },
      "detail": {
        "ops": [
          {
            "action": "delete-object",
            "target": "shared/oci/blobs/sha256/436681949bce0e8d645de26d30b5c0ade6fba606b0aee33f358f3cd5c7984ecc",
            "bytes": 52434565,
            "reason": "unreferenced",
            "last_modified": "2026-10-31T11:34:56.838360686+02:00"
          },
          …
        ],
        "live": 36
      },
      "deletion": {
        "deleted": [
          {
            "target": "shared/oci/blobs/sha256/436681949bce0e8d645de26d30b5c0ade6fba606b0aee33f358f3cd5c7984ecc",
            "bytes": 52434565
          },
          …
        ],
        "not_run": 0
      }
    },
    …
  ],
  "total": {
    "found": 7,
    "bytes": 52454335,
    "bytes_complete": false,
    "skipped": 0,
    "unjudged": 0,
    "aborted": 0,
    "failed": 0,
    "deleted": 7
  }
}
```

## gc frees space in more than one run

[`arcave gc`](../../reference/cli/gc.md) deletes dead savepoint trees, the images and blobs no savepoint uses, the `cdc` snapshots of removed savepoints, and the layer tags no container uses. `arcave gc --dry-run` reports without deleting anything. Some space takes more than one run to come back:

* **An unused image.** Its layers go on the run after the image.
* **An interrupted prune.** If a `cdc` repository's `restic forget --prune` is cut short after the snapshots are forgotten, the next gc prunes that repository again.

`arcave session remove` frees everything a session holds, `cdc` repositories included; `arcave session list --all` lists the trees a failed fork left, and `session remove <id>` deletes one. The default `baseline` session takes `--force`: `arcave session remove baseline --force` deletes it whole, and the next `savepoint create` makes it anew.

### Some layer tags gc never judges

Every rollback leaves an `arcave/…:sp-<savepoint id>` image tag in the daemon, and `arcave gc` removes it once no container uses it. gc only judges the tags of compose projects its session holds: a tag of a compose project no session holds any more, or one committed by an earlier arcave version, stays. List the tags with `docker image ls --filter 'reference=arcave/*'` and remove those by hand.
