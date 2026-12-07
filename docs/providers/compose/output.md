---
title: Compose provider output
description: "The compose provider's part of arcave's output — compose's own events in the progress, and a savepoint record's detail: volumes, writable layers, images and what it does not cover."
keywords: [arcave output, compose provider, detail, not_covered, writable layers, images, compose events]
---

# Compose provider output

## Compose's events

Compose's own per-object events — a container `Stopping`, `Stopped`, `Healthy` — land on the step that caused them: `compose.stop`, `compose.down`, `compose.create`, `compose.start`. The tree shows one line per container under that step. Under `--progress log` each is a record of the step, at debug level while the object is under way and at info once it has settled:

```text
DBG rollback[sp1]/rollback.apply/compose.start msg=Starting resource=container:myapp-db-1 status=in_progress
INF rollback[sp1]/rollback.apply/compose.start msg=Healthy resource=container:myapp-db-1 status=in_progress
```

so `--log-level debug` is how you watch a slow start unfold. In the `--progress json` stream an event about an object carries `resource`, and `"settled": true` once the object has reached its outcome while the step goes on. A `warned` event carries `"in_result": true` when the result repeats the warning — what a savepoint leaves out, a safety snapshot kept, what a gc could not judge or held back.

`--provider-progress tty` hands the terminal to compose's own renderer instead — under `--progress log` only, since two renderers cannot share one terminal; `--provider-progress quiet` drops those events altogether.

## Step kinds

The kinds the compose provider opens under a workflow's own: shown as they are, not promised.

| Kind | What it is |
|---|---|
| `project.introspect` | reading the live compose project |
| `savepoint.hold`, `savepoint.release` | holding the compose project still for a capture and bringing it back after, whatever each service's [capture mode](capture_modes.md); a warning per replica found paused |
| `compose.stop`, `compose.down`, `compose.create`, `compose.start` | a compose operation — the stop under `savepoint.hold`, the start under `savepoint.release`, the rest a rollback's —, one `resource` per container |
| `hook.pre-capture`, `hook.post-capture` → `hook` | a batch over the [hooks](hooks.md#preparing-the-application) of one phase, one `hook` per replica: `step.id` the container, `step.name` `<service>-<replica>`. A failed one carries its `error` and the tail of its stderr, else of its stdout, in `msg`; one skipped or let through by `on-error: continue` is a warning |
| `savepoint.capture` | one savepoint's capture, a safety snapshot's included |
| `volume.capture`, `volume.restore` → `volume` | a batch over the volumes, one `volume` per volume |
| `layer.capture`, `layer.restore` → `layer` | a batch over the writable layers, one `layer` per container |
| `image.capture` → `image` | a batch over the images, one `image` per image |
| `replica.rebuild` → `replica` | the replicas a rollback recreates under their recorded number |
| `down.untag` → `tag` | the restored layer tags a down removes, one `tag` per tag |
| `collector`, `compose-project` → `collector` | under `gc.find`: what each collector found, the daemon's, then each compose project's |
| `eraser`, `compose-project` → `eraser`, then → `gc.delete` → `garbage` | under `gc.erase`: the deletions, one `compose-project` per report, one `garbage` per target — per repository for a restic `forget` |

## `savepoint create`

The services are stopped for the capture and started again when it completes — that is what makes the result application-consistent. A service with [`arcave.capture.mode: pause`](capture_modes.md) is frozen instead, and one with `live` is left running. The sequence is [the savepoint flow](../../internals/how_it_works.md#the-savepoint-flow); what ends up inside is [what a savepoint covers](what_a_savepoint_holds.md#what-a-savepoint-covers).

Everything is captured by default. The `capture` section of the [config](../../reference/configuration.md) turns a kind off for the whole project, and `arcave.*` labels in the compose file leave out or include a service, a volume, a mount, a layer or an image — see [Capture labels](capture_labels.md).

What it records is the savepoint's [`detail`](#detail). Its `summary.units` are `volumes`, always, then `layers` and `images` when the savepoint holds any. The kinds are not added up: a layer's archive carries its image's layers, so only the title's `stored` total is what the savepoint wrote. `summary.notices` spell out each entry of [`detail.not_covered`](#detailnot_covered) and every image named but not stored, the severe first.

## `rollback`

```json
{
  "rolled_back_to": { … the savepoint record … },
  "restored": {
    "units": [
      { "kind": "volumes", "count": 1, "size_bytes": 0, "stored_bytes": 0 },
      { "kind": "layers", "count": 1, "size_bytes": 0, "stored_bytes": 0 }
    ],
    "notices": [
      {
        "message": "the containers run on the savepoint's writable layers",
        "hint": "`docker compose up` of your compose file recreates them on its images and drops those layers"
      }
    ]
  },
  "detail": {
    "volumes": [ … the volumes, in the shape detail.stats[].volume uses … ],
    "writable_layers": [
      {
        "service": "app",
        "replica": 1,
        "container_name": "myapp-app-1",
        "image_id": "sha256:aaaa…",
        "tag": "arcave/myapp-app-1-myapp-latest:sp-019e843e-1650-7000-8000-000000000000"
      }
    ]
  },
  "safety_snapshot": "019e8491-04c8-7000-8000-000000000000"
}
```

`detail` is the compose provider's own body: `volumes` lists the volumes written back, and `writable_layers` names each container layer put back, omitted when the savepoint held none. `tag` is the reference the restored layer answers to in your local Docker daemon: after a rollback the container runs on it, not on the image its compose file names.

`leftover_volumes` is only there for a project with no containers: the docker names of the named volumes that outlived its `docker compose down` and the rollback overwrote, under [`compose.leftover_volumes: overwrite`](configuration.md#compose). No safety snapshot holds what they held. Each is also a severe notice in `restored.notices`, `in_result` on the progress stream. A rollback run again after an interrupted one names none: what those volumes hold is the interrupted rollback's partial writes.

A rollback that succeeded and could not write [the head marker](internals.md#the-head-marker) says so in `restored.notices` with the code `head-marker-not-written`: the next savepoint does not name this one as its parent, and nothing else is affected.

A named volume of the compose project that the savepoint neither declares nor holds — one added since it was taken — is kept with its data, and `restored.notices` names it with the code `volume-undeclared`: see [A volume added since the savepoint stays](rollback_and_deployment.md#a-volume-added-since-the-savepoint-stays).

A savepoint taken on another runtime than the one it is rolled back on — Docker Desktop, Docker Engine or Podman — is warned of before anything is stopped, and `restored.notices` says it with the code `runtime-changed`, naming both: bind mount paths and engine defaults may differ between them. The rollback goes ahead.

| Field | Meaning |
|---|---|
| `detail.volumes` | One entry per volume written back, as the savepoint recorded it. `type` is `named`, `bind` or `anon`, with the matching block. |
| `detail.writable_layers` | One entry per container layer put back: the container it was rebuilt as, the image id, and the `tag` it now answers to in your local daemon. Omitted when the savepoint held no layer. |
| `leftover_volumes` | The Docker names of the named volumes a rollback of a compose project with no containers overwrote: `compose down` kept them, and no safety snapshot holds what they held. Omitted when there are none. |

Each restored layer is tagged `arcave/<compose-project>-<service>-<replica>-<base image>:sp-<savepoint id>`, so `docker images` reads as one row per savepoint under a row per replica. A rollback to the same savepoint again puts the same tag back. The containers run on those tags: a `docker compose up` of your compose file recreates them on its own images and drops the restored layers — roll back again to get them back. [`arcave gc`](../../reference/cli/gc.md) removes a tag once no container uses it.

Every container the rollback builds carries `io.arcave.deployment.*` labels: when it was built (`deployed-at`), the arcave project (`arcave-project`), the session by id and name (`session-id`, `session-name`), the savepoint by id and name (`savepoint-id`, `savepoint-name`), when the savepoint was taken (`savepoint-created-at`) and whether it is a safety snapshot (`savepoint-is-safety-snapshot`), and the replicas it recorded (`service-replicas`, such as `db=1;web=1,3`). [`arcave status`](../../reference/cli/status.md) reads them to tell what is deployed and what was rebuilt outside arcave since, and [`arcave down`](../../reference/cli/down.md) to tell whose environment it is about to end. Every network and named volume the rollback creates carries `io.arcave.origin.*` instead — the build that created it, see [Rollback and deployment](rollback_and_deployment.md#a-deployment-lives-in-the-daemon). None of these labels counts toward compose's `config-hash`, so the `docker compose up` you run afterwards does not take them for a change.

Everything that can fail is done while the project is still up: both backend sets are built, the recorded spec is parsed, and every stored layer is loaded into the daemon before the first container is stopped.

What the rollback puts back is what the savepoint holds, whatever the compose file's [capture labels](capture_labels.md) say now. A container whose layer the savepoint left out is created fresh from its image, and an anonymous volume it left out comes back empty. The safety snapshot captures everything the rollback is about to overwrite, whatever the labels say.

## `up`

`up` prints what [`arcave up`](../../reference/cli/up.md#output) describes; the compose provider's part is `detail`, as in [`rollback`](#rollback), with one difference:

| Field | Meaning |
|---|---|
| `detail.writable_layers` | One entry per container layer put back, with the `tag` it now answers to. Omitted when the savepoint held no layer. |

Every container gets the `io.arcave.deployment.*` labels a rollback writes, so [`arcave status`](../../reference/cli/status.md) and [`arcave down`](../../reference/cli/down.md) know it as this session's. [`compose.leftover_volumes`](configuration.md#compose) plays no part: a leftover volume refuses an `up`, or `--force` drops it.

## `down`

`down` prints what [`arcave down`](../../reference/cli/down.md#output) describes and carries no `detail`. For the compose project, `discarded` names its containers, the volumes it owns and its networks, and `removed_tags` the `arcave/…:sp-<savepoint>` tags of its restored layers, whichever session restored them. External volumes and bind mounts are never touched.

A network another container still uses and a tag the daemon will not remove are notices, never the down's failure. A volume something outside the compose project still holds is: see below.

## `status`

```json
{
  "compose_project": "myapp",
  "checked_at": "2026-11-07T17:14:00Z",
  "state": "degraded",
  "session": {"id": "00000000-0000-0000-0000-000000000001", "name": "baseline"},
  "deployment": {
    "deployed_at": "2026-11-07T14:02:11Z",
    "arcave_project": "myapp",
    "session": {"id": "00000000-0000-0000-0000-000000000001", "name": "baseline"},
    "savepoint": {
      "id": "019e843e-…", "name": "before-migration", "created_at": "2026-11-06T19:41:00Z",
      "safety_snapshot": false,
      "description": "the schema before 0042"
    },
    "record": "found"
  },
  "rollback_in_flight": null,
  "head": null,
  "unreadable": [],
  "notices": [{"code": "replica-recreated", "message": "web-2 was recreated outside arcave …"}],
  "detail": {
    "source": "mixed",
    "replaced": 1,
    "services": [
      {
        "name": "web", "state": "running", "replicas_expected": 2, "replicas_up": 2,
        "replicas": [
          {
            "number": 2, "container": "myapp-web-2", "container_id": "…", "state": "running",
            "exit_code": 0, "oom_killed": false, "restart_count": 0,
            "created_at": "…", "started_at": "…",
            "replaces": "myapp-web-2", "in_deployment": false, "in_savepoint": true,
            "ports": [{"container_port": 80, "protocol": "tcp", "host_ip": "0.0.0.0", "host_port": 8080}]
          }
        ]
      }
    ]
  }
}
```

`detail` is the compose provider's body of the status:

- `source` says what built the containers: `savepoint` when every one carries the deployment's labels, `mixed` when some do, `compose` when none does; absent with no container.
- `replaced` counts the replicas the savepoint recorded that were recreated outside arcave since — those with `in_deployment` `false` and `in_savepoint` `true` — and is absent at `0`.
- `services` is every service the daemon runs or the deployed savepoint recorded, by name; `[]` with none. A replica's `state` is `running`, `completed`, `exited`, `restarting`, `created`, `paused`, `removing`, `dead`, or `missing` for one the deployed savepoint recorded and the daemon does not hold; `health` is `healthy`, `unhealthy` or `starting`, and absent with no healthcheck or once the container stopped. `in_deployment` marks a container the deployment built and `in_savepoint` a replica the savepoint recorded: `false`/`true` was recreated outside arcave, `false`/`false` was added since. `replaces` is the container compose recreated this one over. `replicas_expected` is absent with nothing deployed.

`state`, besides `rollback-pending`, is `absent`, `stopped`, `degraded`, `starting` or `running` — see [States](#states).

### States

The compose provider's words for `state` — the first that applies:

| `state` | When |
|---|---|
| `absent` | No container. |
| `stopped` | No container runs, one at least exited or was never started (a completed job aside), and no replica is missing, paused, restarting, dead or being removed. |
| `degraded` | A recorded replica is missing, exited with a code other than `0`, restarting, paused, created and never started, dead, being removed, or unhealthy. |
| `starting` | Nothing is wrong, but a healthcheck is still starting. |
| `running` | Every replica runs — healthy where it has a healthcheck —, completed its job, or exited `0`. |

A replica is `completed` when it exited `0` and another service waits on it with `depends_on: {condition: service_completed_successfully}`: a migration, say. Any other container that exited `0` is `exited`: `status` cannot tell a job no service waits on from a database stopped by hand, which exits `0` too. Such a replica does not make the compose project `degraded`; the table shows `exited 0`, and a `replica-exited` warning names it while something else still runs. Once every container is stopped, `compose-project-stopped` says so once, and a replica that exited `0` adds no warning of its own. An exit code other than `0` is a failure, whatever the service.

### Warning codes

| Code | What happened | What to do |
|---|---|---|
| `inflight-marker-unreadable` | A marker volume's `io.arcave.inflight.*` labels do not parse, or the daemon's volumes could not be listed. | See [the troubleshooting page](../../reference/interrupted_rollback.md#an-interrupted-rollback). |
| `deployment-labels-unreadable` | What arcave marked a container with does not parse: edited by hand, or written by another arcave. It counts as deployed by none. | — |
| `volume-not-restored`, `layer-not-restored` | A label or the config left that out of the deployed savepoint, as its record says: a volume kept what it held, an anonymous volume came back empty, a writable layer started fresh. Not reported once the record is gone. | — |
| `replica-missing` | A replica the deployed savepoint recorded is gone. | A rollback to the deployed savepoint rebuilds it, and puts the savepoint's volumes back: `savepoint create` first keeps today's data. |
| `replica-exited` | The container exited. With a code other than `0` the warning is severe, and says out of memory, killed or terminated where the daemon tells. An exit `0` is named only while another container still runs: with every container stopped, `compose-project-stopped` covers it. A process with no SIGTERM handler exits `143` (terminated) or `137` (killed) at a `docker compose stop`, and is named even then. | `docker logs <container>`. A replica that exited `0` was stopped by hand or finished its job. |
| `replica-dead`, `replica-removing`, `replica-restarting`, `replica-created` | The container is not doing its work. | `docker logs <container>`; `docker start <container>` for one never started. |
| `replica-paused` | Paused, by hand most likely. | `docker unpause <container>`. |
| `replica-restarted` | It runs, but restarted since it was created. | `docker logs <container>`. |
| `replica-unhealthy` | Its healthcheck fails. | `docker inspect --format '{{json .State.Health}}' <container>`. |
| `replica-recreated` | Something rebuilt the container after the rollback. Its volumes are as they were; a writable layer the rollback put back is gone, which the warning says while the savepoint's record is there to tell. | `arcave savepoint create` keeps it; a rollback to the deployed savepoint puts it back. |
| `replica-added` | A replica or a service the deployed savepoint did not record. | — |
| `compose-project-stopped` | No container runs. | A `savepoint create` or a rollback stops them while it runs; otherwise `docker compose -p <project> start`. |

### What it reads

A rollback — or an [`up`](../../reference/cli/up.md) — marks every container it builds, so `status` reads what is deployed — which savepoint, from which session, when — off the Docker daemon alone: it answers even after the savepoint or its session is removed. A container recreated outside arcave — `docker compose up` of your own file, say — is no longer part of the rollback, and `status` warns of it; once every container was recreated, the title says `not deployed by arcave`.

`status` reads the containers alone — their labels, state, health and ports — and nothing they mount or run on, so a volume or an image the daemon cannot answer for does not fail it.

## MCP results

What the compose provider adds to the results of the [MCP tools](../../reference/mcp/index.md).

**`savepoint_create`.** `summary.notices` spell out what the savepoint does **not** hold, as `detail.not_covered` lists it — skipped mounts with a reason code, services without a captured volume, containers killed at the stop deadline, `pre-capture` hooks that failed and were let through, replica gaps, unresolvable images, and layers or images a [capture label](capture_labels.md) left out. The tool's description tells an agent to report them before relying on the savepoint.

**`rollback`.** A project with no containers is built from the savepoint's spec instead, with no safety snapshot, and [`compose.leftover_volumes`](configuration.md#compose) from the config decides about the named volumes it still owns — see [Rolling back a project that is not running](../../reference/cli/rollback.md#rolling-back-a-project-that-is-not-running). `restored` counts what was put back and carries the warnings; `detail` is the compose provider's own body, its `writable_layers` omitted when the savepoint held no layer. `leftover_volumes` appears only when a project with no containers was rebuilt over named volumes that outlived its `down`: it lists their docker names, each overwritten with no safety snapshot holding what it held. The tool's description tells an agent to report it.

**`up`.** A refusal says how to get past it, in the tool's own terms:

Error: `the daemon holds the compose project already`

**`down`.** The compose project's containers, networks, the volumes it owns, its containers' anonymous volumes and its restored layer tags go. External volumes and bind mounts stay. A volume something outside the compose project still holds refuses it too, naming the holder; a network another container uses stays, with a notice.

## `detail`

The compose provider's body: what the savepoint holds, in the provider's own terms.

```json title="detail of a savepoint of myapp"
{
  "stats": [
    {
      "volume": {
        "object_id": "volume-named-myapp_pgdata",
        "compose_project": "myapp",
        "type": "named",
        "backend": "fullcopy",
        "named": {
          "volume_name": "myapp_pgdata",
          "used_by": [
            {
              "service": "db",
              "target": "/var/lib/postgresql/data"
            }
          ]
        }
      },
      "type": "fullcopy",
      "size_bytes": 40863232,
      "stored_bytes": 3919032,
      "payload": {
        "compression": "zstd"
      }
    }
  ],
  "writable_layers": [
    {
      "service": "app",
      "replica": 1,
      "container_id": "1886b4bf7a8a88a70845594686adddfd78aad8ce96a2ecab4e4468a4c98db8ca",
      "container_name": "myapp-app-1",
      "committed_image_id": "sha256:f68cd146c87c7e1e7606d02065a872eed3eafafa97ca55b8836c2785445b72da",
      "imagebackend": "dedupcopy",
      "upstream_image_id": "sha256:39c1995c80982badee967125886cce5097338509b7f56d05105e8ccbd3375ec5",
      "upstream_image_ref": "myapp:latest",
      "size_bytes": 4096126,
      "stored_bytes": 3807
    },
    {
      "service": "db",
      "replica": 1,
      "container_id": "22c7d216e10d814dfaba822285cd82e0d59d118ba6c1a941e170a5c4a7f3fc1f",
      "container_name": "myapp-db-1",
      "committed_image_id": "sha256:6b3f960b737dff8f5ac90b9538610413cafe14be340f3635dc4cbb279ddc3035",
      "imagebackend": "dedupcopy",
      "upstream_image_id": "sha256:1a6ab3f5345eb6dbe04a1349529caabdb0ab09293a09590fad07b2246bfa4b54",
      "upstream_image_ref": "postgres:16",
      "size_bytes": 158913382,
      "stored_bytes": 16783
    }
  ],
  "images": [
    {
      "id": "sha256:39c1995c80982badee967125886cce5097338509b7f56d05105e8ccbd3375ec5",
      "refs": [
        "myapp:latest"
      ],
      "repo_digests": [
        "myapp@sha256:39c1995c80982badee967125886cce5097338509b7f56d05105e8ccbd3375ec5"
      ],
      "size_bytes": 13580222,
      "stored_bytes": 4097189,
      "stored": true
    },
    {
      "id": "sha256:1a6ab3f5345eb6dbe04a1349529caabdb0ab09293a09590fad07b2246bfa4b54",
      "refs": [
        "postgres:16"
      ],
      "repo_digests": [
        "postgres@sha256:1a6ab3f5345eb6dbe04a1349529caabdb0ab09293a09590fad07b2246bfa4b54"
      ],
      "size_bytes": 657586103,
      "stored_bytes": 164698711,
      "stored": true
    }
  ],
  "spec": {
    "format": "compose-yaml"
  },
  "not_covered": {
    "services_without_volumes": [
      "app"
    ]
  }
}
```

| Field | Type | Meaning |
|---|---|---|
| `stats` | array | One entry per captured volume. Omitted when there are none. |
| `writable_layers` | array | One entry per container whose writable layer was captured. Omitted when there are none. |
| `images` | array | One entry per distinct image a service's `image:` names, kept so a container whose layer was left out can be rebuilt. Omitted when there are none. |
| `spec` | object | `{"format": "compose-yaml"}` — the compose spec a rollback rebuilds the project from. |
| `not_covered` | object | What the savepoint does **not** hold. Omitted when it holds everything. |

```shell title="What a savepoint covers"
arcave savepoint list | jq -r '.[0].detail.stats[].volume.object_id'
```

### `detail.stats[]`

`volume.object_id` is the volume's name in the store — see [Object ids](internals.md#object-ids). `volume.type` is `named`, `bind` or `anon`, and the block of that name carries its addressing:

| `type` | Block | Fields |
|---|---|---|
| `named` | `named` | `volume_name`, and `used_by[]` of `{service, target, read_only, subpath}` |
| `bind` | `bind` | `service`, `target`, `source` (the host path), `read_only` |
| `anon` | `anon` | `service`, `replica`, `target`, `read_only`, `subpath` |

`read_only` and `subpath` are omitted when unset. `size_bytes` is the volume as the backend measured it — the tar archive for `fullcopy`, the bytes read for `cdc` — and `stored_bytes` what this capture added to the store, omitted when it added nothing: `fullcopy` stores the archive whole, zstd-compressed unless `backends.fullcopy.compression` is `none`, when the two are equal; `cdc` stores only the chunks that changed, compressed. `reused_bytes` is what of `size_bytes` the backend found already stored, omitted when none was: `cdc`'s unchanged chunks, counted before compression, so `stored_bytes` and `reused_bytes` need not add up to `size_bytes`. `payload` is the capturing backend's own bookkeeping, and only that backend reads it:

| Backend | `payload` |
|---|---|
| `fullcopy` | `{"compression": …}` — `zstd` or `none`, the format the archive is stored in |
| `cdc` | `{"restic_snapshot_id": …}` — the restic snapshot the capture made |

### `detail.writable_layers[]`

`replica` is compose's own container number, counted from 1, and `container_name` the name a rollback gives the container back. `committed_image_id` is the image the commit made — the image plus the container's changes. `imagebackend` is `dedupcopy` (the default: split into blobs shared across savepoints) or `fullcopy` (one whole archive), as `writable_layers.backend` or a label chose. `upstream_image_id` and `upstream_image_ref` name the image the layer sits on; they are omitted when arcave could not name it. `size_bytes` is the committed image's archive size; `stored_bytes` is what this capture added to the store once the bytes already there were recognised, and omitted when it added nothing. The gap between the two is the deduplication, in your own output.

### `detail.images[]`

One entry per distinct image the services run, stored once for every savepoint and replica naming it. `id` is the image's id; `refs` and `repo_digests` are its names, omitted when it has none. `stored_bytes` is what this savepoint added — omitted when the image was already in the store. `stored` is `false` when neither the store nor the daemon held the image, or the daemon failed to hand it over: only its identity is recorded, with a warning, and a rollback needs it pullable to rebuild a container on it.

### `detail.not_covered`

Every field is omitted when empty, and `not_covered` itself when all are. Each entry is also spelled out in `summary.notices`.

| Field | Entries | Meaning |
|---|---|---|
| `mounts` | `{volume, service, replica, target, raw_type, reason, detail}` | Mounts the savepoint does not hold. `reason` is a stable code: `excluded` (a label or the config left it out), `tmpfs`, `npipe`, `image`, `cluster`, `unknown_type`, `inherited_from_outside` (a `volumes_from` of a container outside the project). `volume` names a named volume left out whole; `service` and `target` a mount. |
| `services_without_volumes` | service names | Services no captured volume belongs to; only their writable layer is held. |
| `killed_containers` | `{service, replica, container}` | Containers killed at the stop deadline: their volumes may hold a crash state. |
| `replica_gaps` | `{service, replicas, missing}` | Services whose replicas are not numbered 1..N; a rollback brings back exactly `replicas`. |
| `unresolved_images` | `{service, replica, container, image}` | Containers whose image cannot be named: only a held writable layer brings them back. |
| `writable_layers` | `{service, replica, container, reason, detail}` | Replicas whose writable layer was left out; a rollback creates them fresh from their image. `reason` is `excluded` (a label or the config left it out) or `image_gone` (the image the container ran on was gone from Docker and the store held no copy). |
| `images` | `{service, image, reason, detail}` | Services whose image bytes were left out. |
| `failed_hooks` | `{service, replica, container, hook, exit_code, error}` | `pre-capture` [hooks](hooks.md#preparing-the-application) that failed under `on-error: continue`: the savepoint was taken, and the application may not have been prepared. `exit_code` is absent for a hook that timed out or that the daemon did not run; `error` says how it failed (`exit 3: <its last line of stderr, else of stdout>`, `timed out after 2m0s`). A failed `post-capture` hook is not here: it runs after the record is committed. |

```json
{
  "mounts": [
    { "service": "app", "target": "/tmp/cache", "raw_type": "tmpfs", "reason": "tmpfs" },
    { "volume": "myapp_scratch", "raw_type": "volume", "reason": "excluded", "detail": "arcave.capture=false on volume myapp_scratch" }
  ],
  "services_without_volumes": ["worker"]
}
```
