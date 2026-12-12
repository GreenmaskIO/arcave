---
title: arcave rollback
description: Return the environment to an arcave savepoint, behind an automatic safety snapshot.
keywords: [arcave rollback, savepoint, safety snapshot, compose spec, volume data]
---

import Tabs from '@theme/Tabs';
import TabItem from '@theme/TabItem';

# arcave rollback

Returns the environment to a savepoint.

```text title="Synopsis"
arcave rollback <savepoint-id|name|latest>
```

Exactly one argument is required.

arcave rebuilds the environment the savepoint recorded. When the environment is running, all of it happens behind a safety snapshot arcave replays by itself if anything fails, and which stays afterwards: rolling back to its id, which the result names, undoes the rollback. The whole sequence, its phases and their remedies are in [Rollback and deployment](../../providers/compose/rollback_and_deployment.md).

**A rollback is destructive.** Every volume it covers is overwritten with the savepoint's data — bind mounts, which are your own host directories, included; a volume a service reaches through `subpath:` goes back whole. Anything written since the savepoint is gone.

## Rolling back a project that is not running

An environment with nothing running is rolled back too, with no safety snapshot. For a compose project: [A project with no containers](../../providers/compose/rollback_and_deployment.md#a-project-with-no-containers).

## Flags

| Flag | Default | Description |
|---|---|---|
| `--no-safety-snapshot` | | Take no safety snapshot: faster, but what the environment held is gone for good, nothing can undo the rollback, and after a failure the project stays as it is until you run the same rollback again. |
| `--safety-snapshot` | | Take a safety snapshot first. |

Without either flag, [`rollback.safety_snapshot`](../configuration.md#rollback) decides, and takes a safety snapshot unless set to `false`. Either flag overrides it for one run; they cannot be combined, and neither takes a value.

The bound it waits on before deciding a start has failed is the provider's: for a compose project, [`compose.wait_timeout`](../../providers/compose/configuration.md#compose). It is a config key with no flag, so one run raises it through its variable.

```shell
ARCAVE_COMPOSE_WAIT_TIMEOUT=5m arcave rollback latest
```

Raise it whenever a health check is slower than two minutes: a healthy-but-slow start otherwise reads as a failed rollback and triggers a replay you did not want.

## Safety snapshots pile up until you run gc

Every rollback of a running project leaves a safety snapshot. [`arcave gc`](gc.md) retires them, past the newest [`gc.safety_snapshots.retain_recent`](../configuration.md#gc) of each compose project, and **it runs only when you run it**: periodically, or right after the rollback.

```shell
arcave rollback latest && arcave gc
```

## Selecting the savepoint

| Token | Resolves as |
|---|---|
| `latest` | The savepoint with the newest `created_at`. A reserved word. |
| A canonical UUID | An **id**. Exact, and it never falls back to a name. |
| Anything else | A **name**. |

```shell
arcave rollback latest
arcave rollback 019e843e-1650-7000-8000-000000000000
arcave rollback before-migration
```

An id is the only form that reaches a hidden [safety snapshot](savepoint_list.md#safety-snapshots-are-hidden). A name matching several savepoints is an error listing the candidates, never a guess.

## Output

On a terminal, the final tree of the steps on stderr and a summary on stdout; in a script, or with `--format json`, JSON on stdout.

<Tabs groupId="output">
<TabItem value="terminal" label="Terminal" default>

```shell
arcave rollback before-migration
```

```text title="stderr + stdout"
✔ rollback before-migration                                       8.6s
├── ✔ project.introspect                                          0.0s
├── ✔ rollback.prepare                                            1.3s
├── ✔ rollback.safety-snapshot                                    2.7s
│   └── ✔ savepoint.capture 019e8491-04c8-7000-8000-000000000000  2.4s
│         ! not covered: 1 service(s) without volumes
├── ✔ rollback.apply                                              3.5s
└── ✔ rollback.cleanup                                            0.0s

Rolled back to before-migration · 019e843e-1650-7000-8000-000000000000 · 2026-06-01 19:41:12
  volumes   1
  layers    2
  safety    taken

Warnings (1)
  ! the containers run on the savepoint's writable layers
    → `docker compose up` of your compose file recreates them on its images and drops those layers

  undo it:  arcave -p myapp rollback 019e8491-04c8-7000-8000-000000000000
```

</TabItem>
<TabItem value="json" label="JSON">

```shell
arcave rollback before-migration --format json
```

```json title="stdout"
{
  "rolled_back_to": {
    "id": "019e843e-1650-7000-8000-000000000000",
    "name": "before-migration",
    "description": "before the v2 schema",
    "created_at": "2026-06-01T19:41:12.123456789Z",
    "provider": "compose",
    "summary": { "units": [ … ], "notices": [ … ] },
    "detail": { … }
  },
  "restored": {
    "units": [
      { "kind": "volumes", "count": 1, "size_bytes": 0, "stored_bytes": 0 },
      { "kind": "layers", "count": 2, "size_bytes": 0, "stored_bytes": 0 }
    ],
    "notices": [
      {
        "message": "the containers run on the savepoint's writable layers",
        "hint": "`docker compose up` of your compose file recreates them on its images and drops those layers"
      }
    ]
  },
  "detail": { … the provider's … },
  "safety_snapshot": "019e8491-04c8-7000-8000-000000000000"
}
```

</TabItem>
</Tabs>

Rolling back to a safety snapshot — undoing a rollback — titles the summary by the state it holds, the one before the rollback it was taken before, at that rollback's time; the savepoint named is that rollback's target, not what was restored:

```text title="stdout"
Rolled back to the state before rollback to before-migration · 019e8491-04c8-7000-8000-000000000000 · 2026-06-01 21:22:37
```

| Field | Meaning |
|---|---|
| `rolled_back_to` | The savepoint record that was applied, whole: see [the savepoint record](../output.md#the-savepoint-record). A safety snapshot's has an empty `name` and carries `taken_before_rollback_to`. |
| `restored` | What was put back. `units` counts it by kind; `size_bytes` and `stored_bytes` are `0`, since a restore stores nothing. `notices` are the summary's `Warnings`, the severe first, each a `message` and an optional `hint`; omitted when there are none. |
| `detail` | The provider's own body, which arcave does not interpret; the compose provider's is in [`rollback`](../../providers/compose/output.md#rollback). |
| `safety_snapshot` | The id of the safety snapshot the rollback took: rolling back to it undoes the rollback. Omitted when none was taken: the compose project had no containers, or `--no-safety-snapshot` or `rollback.safety_snapshot: false` turned it off. |
| `leftover_volumes` | The Docker names of volumes a compose project with no containers left behind, which the rollback overwrote with nothing to undo it. Omitted otherwise. |

## Errors

- **`savepoint not found`:** check `arcave savepoint list`.
- **`… savepoints are named …`:** name it by id.
- **`no savepoints exist`:** take one first.
- **`no savepoint has been taken in the default session yet`:** `baseline` is not created yet; `arcave savepoint create` creates it.
- **`rollback to savepoint … was interrupted`:** run the `arcave rollback` the error names — [An interrupted rollback](../interrupted_rollback.md#an-interrupted-rollback).
- **`another arcave command is already running in this project`:** wait for it to finish.
- **`session … is locked by …`:** another run, possibly on another machine sharing the store, works in this session: wait for it to finish.
- **`compose project … is locked on the daemon by …`:** another arcave command has worked on the compose project through the same daemon for over 60 seconds: wait for it to finish.
- **`pre-rollback safety snapshot failed`:** nothing was changed; the services are started again.
- **`rollback failed: …; reverted to the pre-rollback state`:** you are where you started.
- **`rollback failed: …; the revert failed`:** the safety snapshot is the last copy of the old state — [An interrupted rollback](../interrupted_rollback.md#an-interrupted-rollback).
- **`rollback failed`, under `--no-safety-snapshot`:** run the same rollback again.
- **`interrupted`:** nothing was torn down.

The compose provider's errors: [`arcave rollback`](../../providers/compose/troubleshooting.md#arcave-rollback).

## Next step

[Troubleshooting](../troubleshooting.md) — what to do when a rollback did not finish.
