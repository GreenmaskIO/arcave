---
title: arcave savepoint create
description: Capture an application-consistent savepoint of the environment.
keywords: [arcave savepoint create, volume capture, writable layer, compose spec, docker compose]
---

import Tabs from '@theme/Tabs';
import TabItem from '@theme/TabItem';

# arcave savepoint create

Captures a savepoint of the environment.

```text title="Synopsis"
arcave savepoint create [name] [flags]
```

The sequence is [the savepoint flow](../../internals/how_it_works.md#the-savepoint-flow). What the compose provider captures, and how it holds the services still, is in [What a savepoint holds](../../providers/compose/what_a_savepoint_holds.md) and [Capture modes](../../providers/compose/capture_modes.md).

## Flags

| Flag | Default | Description |
|---|---|---|
| `--name` | — | The savepoint's name. Equivalent to the positional argument. |
| `--description` | — | What this savepoint is being taken before. |

Neither is a config key: both are per-run values. Global flags apply. The health-check wait after the restart is the provider's to bound: for a compose project slower than two minutes to come back, raise [`compose.wait_timeout`](../../providers/compose/configuration.md#compose) (`ARCAVE_COMPOSE_WAIT_TIMEOUT=5m`). `--log-level debug` shows a slow capture as it unfolds.

The name may be a positional argument, `--name`, or both. Both is an error only when they disagree:

```shell
arcave savepoint create before-migration
arcave savepoint create --name before-migration
arcave savepoint create before-migration --name before-migration   # fine
arcave savepoint create before-migration --name something-else     # savepoint name given both as argument and --name
```

A savepoint does not need a name. The id is assigned either way, and a script reads it off the JSON:

```shell
ID=$(arcave savepoint create | jq -r .id)
```

A name is unique within the compose project and session: `savepoint create` refuses one another savepoint already carries (safety snapshots aside), one containing `/`, and one `rollback` would read as something else — `latest`, or a savepoint id. All are refused before anything is stopped.

## Output

On a terminal, the final tree of the steps on stderr and a summary of what was captured on stdout; in a script, or with `--format json`, the savepoint record as JSON on stdout. The summary's `size` is what the savepoint holds and `stored` what it added to the store; its `Warnings` are `summary.notices`.

<Tabs groupId="output">
<TabItem value="terminal" label="Terminal" default>

```shell
arcave savepoint create before-migration --description "before the v2 schema"
```

```text title="stderr + stdout"
✔ savepoint.create before-migration       7.1s
├── ✔ project.introspect                  0.1s
├── ✔ savepoint.hold                      0.2s
├── ✔ savepoint.capture before-migration  3.6s
└── ✔ savepoint.release                   2.2s

Savepoint before-migration · 019e843e-1650-7000-8000-000000000000 · 19:41:12 · stored 173 MB
            count     size   stored
  volumes       1  40.9 MB   3.9 MB
  layers        2   163 MB  20.6 KB
  images        2   671 MB   169 MB

Warnings (1)
  ! app has no volumes: only its writable layer is held

  roll back:  arcave -p myapp rollback before-migration
```

</TabItem>
<TabItem value="json" label="JSON">

```shell
arcave savepoint create before-migration --description "before the v2 schema" --format json
```

```json title="stdout"
{
  "id": "019e843e-1650-7000-8000-000000000000",
  "name": "before-migration",
  "description": "before the v2 schema",
  "created_at": "2026-06-01T19:41:12.123456789Z",
  "provider": "compose",
  "summary": {
    "units": [
      { "kind": "volumes", "count": 1, "size_bytes": 40863232, "stored_bytes": 3919032 },
      { "kind": "layers", "count": 2, "size_bytes": 163009508, "stored_bytes": 20590 },
      { "kind": "images", "count": 2, "size_bytes": 671166325, "stored_bytes": 168795900 }
    ],
    "notices": [
      { "message": "app has no volumes: only its writable layer is held" }
    ]
  },
  "detail": { … the provider's … }
}
```

</TabItem>
</Tabs>

| Field | Meaning |
|---|---|
| `id` | The savepoint's id, a UUIDv7: what `rollback` and `savepoint remove` take. |
| `name` | The name given, or `""`. |
| `description` | The `--description` given, or `""`. |
| `labels` | Marks the record carries; omitted on a savepoint this command takes. |
| `taken_before_rollback_to` | A safety snapshot's alone; omitted on a savepoint this command takes. |
| `parent` | The savepoint the environment stood at when this one was taken: `{session: {id, name}, id, name}`. Omitted when nothing said: see [the savepoint record](../output.md#the-savepoint-record). |
| `created_at` | When it was captured, RFC 3339 with nanoseconds. |
| `provider` | The provider that took it: `compose`. |
| `summary` | `units` counts what was captured by kind — `size_bytes` what the savepoint holds, `stored_bytes` what it added to the store. `notices` say what the savepoint does not hold, the severe first: the summary's `Warnings`. **Read them before relying on the savepoint.** |
| `detail` | The provider's own body; the compose provider's is in [`savepoint create`](../../providers/compose/output.md#savepoint-create). |

The record's fields as every command prints it: [the savepoint record](../output.md#the-savepoint-record).

## Errors

### Refused: nothing was touched

- **`savepoint name is already taken`:** pick another name.
- **`invalid savepoint name`:** drop the `/`; `latest` and savepoint ids are reserved.
- **`savepoint name given both as argument and --name`:** the two disagree: pass one.
- **`no containers found: bring the compose project up once, or name another project with -p`:** the daemon holds no container of the compose project: start it, or check `-p`.
- **`rollback to savepoint … was interrupted`:** run the `arcave rollback` the error names; see [An interrupted rollback](../interrupted_rollback.md#an-interrupted-rollback).
- **`another arcave command is already running in this project`:** wait for it to finish.
- **`session … is locked by …`:** another run, possibly on another machine sharing the store, works in this session: wait for it to finish.
- **`compose project … is locked on the daemon by …`:** another arcave command has worked on the compose project through the same daemon for over 60 seconds: wait for it to finish.

### No savepoint was taken

- **`capture directory is not empty`:** an interrupted run left data where this one would write: check it before removing it.
- **`heartbeat lost`:** the store was unreachable; nothing was committed. Check the store.
- **`…; the services were not resumed: …`:** the capture failed and the services could not be started again: nothing was committed, and the compose project is left stopped.

### The savepoint was taken

- **`savepoint … committed; bringing the project back`:** **the savepoint is complete**: only the restart or a `post-capture` hook failed. Check the project.

A capture that fails before its record is committed leaves no savepoint, and the services are started again. The compose provider's errors: [`arcave savepoint create`](../../providers/compose/troubleshooting.md#arcave-savepoint-create).

## Next step

[`arcave savepoint list`](savepoint_list.md) — find what you captured.
