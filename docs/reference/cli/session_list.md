---
title: arcave session list
description: List the project's arcave sessions with their status, savepoint counts, compose projects and size in the store.
keywords: [arcave session list, sessions, fork, docker compose, savepoint]
---

import Tabs from '@theme/Tabs';
import TabItem from '@theme/TabItem';

# arcave session list

The project's sessions, newest first, or oldest first with `--sort asc`: each one's id, name, `status`, `current_source` on the current one — the session a command naming none works in, or the one `--session` names —, when it was created, the session it was forked from, how many savepoints it holds — `savepoint_count`, safety snapshots counted apart in `safety_snapshot_count` and, on a terminal, as `(+1 safety)` —, the compose projects they belong to, and `size_bytes` — what the session occupies in the store. On a terminal they are a table, the current session marked `*`; in a script, a JSON array.

```text title="Synopsis"
arcave session list [--all] [--sort desc|asc]
```

It reads the store alone — no daemon, no lock — and writes nothing. `baseline` is listed once the first `savepoint create` has created it.

## Flags

| Flag | Default | Description |
|---|---|---|
| `--all` | `false` | Also list the session directories that never got their record. |
| `--sort` | `desc` | Order by age: `desc` lists the newest first, `asc` the oldest. |

Global flags apply — see [the CLI reference](index.md#global-flags).

## Status

Without `--all` every session listed is `ready`. `--all` adds the session directories that never got their record — what a fork leaves while it copies, or after it failed. They have no name; address them by id.

| `status` | Meaning |
|---|---|
| `ready` | A session you can work in. |
| `cloning` | A fork is copying it, or died within the last 30 minutes without saying so. |
| `failed` | A fork that failed, with its `error`, or one silent for 30 minutes. [`session remove <id>`](session_remove.md) removes it. |
| `incomplete` | Neither: an interrupted `session remove`, or a directory arcave did not write. `session remove <id>` removes it. |
| `unknown` | Its heartbeat could not be read, or reports an operation other than a fork still running; `error` says which. |

## Size

`size_bytes` is measured from the store, not added up from the savepoints: it counts everything under the session's directory — volume data, container layers, the image blobs its savepoints share, and data a removed savepoint left behind. That is exactly what `session remove` frees.

## Output

```shell
arcave session list
```

<Tabs groupId="output">
<TabItem value="terminal" label="Terminal" default>

```text title="stdout"
  NAME                ID                                    CREATED           SAVEPOINTS  SIZE    COMPOSE PROJECTS
* feat/add-new-table  019a0c2f-4a6d-7e4b-9a2c-1d5e8b7a4c31  2026-10-10 12:00  3           292 MB  shop
  baseline            019a0a8e-3b52-7c1d-8e4f-6a2b9d0c5e17  2026-10-08 09:30  2           251 MB  shop
```

With `ARCAVE_SESSION=baseline` set over that, the star moves and the listing says what it hides:

```text title="stdout"
  NAME                ID                                    CREATED           SAVEPOINTS  SIZE    COMPOSE PROJECTS
  feat/add-new-table  019a0c2f-4a6d-7e4b-9a2c-1d5e8b7a4c31  2026-10-10 12:00  3           292 MB  shop
* baseline            019a0a8e-3b52-7c1d-8e4f-6a2b9d0c5e17  2026-10-08 09:30  2           251 MB  shop

Current session overridden by ARCAVE_SESSION; without it: feat/add-new-table.
```

`STATUS` is a column only when a row is not `ready` — under `--all`, when it finds a session directory without a record. A current-session pointer naming a deleted session stars no row; a warning on stderr says so, with the way out.

</TabItem>
<TabItem value="json" label="JSON">

```json title="stdout"
[
  {"id": "019a0c2f-4a6d-7e4b-9a2c-1d5e8b7a4c31", "name": "feat/add-new-table",
   "created_at": "2026-10-10T12:00:00Z", "from": {"session": "019a0a8e-3b52-7c1d-8e4f-6a2b9d0c5e17"},
   "status": "ready", "current_source": {"source": "pointer"}, "savepoint_count": 3, "safety_snapshot_count": 0, "compose_projects": ["shop"], "size_bytes": 291585156},
  {"id": "019a0a8e-3b52-7c1d-8e4f-6a2b9d0c5e17", "name": "baseline",
   "created_at": "2026-10-08T09:30:00Z",
   "status": "ready", "savepoint_count": 2, "safety_snapshot_count": 0, "compose_projects": ["shop"], "size_bytes": 250689663}
]
```

</TabItem>
</Tabs>

A JSON array of entries, `[]` when there are none:

| Field | Meaning |
|---|---|
| `id` | The session's id. |
| `name` | Its name, or `""`; a directory without a record has none. |
| `created_at` | RFC 3339. Omitted for a directory without a record. |
| `from` | `{"session": <id>}`, the session it was forked from. Omitted for one created empty. |
| `status` | One of the [statuses](#status) above. |
| `current_source` | Only on the current session: what named it, as [`session current`](session_current.md) prints it. |
| `error` | Why a `failed` fork failed, or why an `unknown` directory could not be told. Omitted otherwise. |
| `savepoint_count` | Its savepoints, safety snapshots not counted. |
| `safety_snapshot_count` | Its safety snapshots. |
| `compose_projects` | The compose projects it holds a savepoint of, by name. |
| `size_bytes` | What its directory occupies in the store. |

## Errors

- **`invalid sort order`:** pass `desc` or `asc`.
- **`the current-session pointer cannot be read`:** `arcave session unset`, or `arcave session set <session>`.

## Next step

[`arcave session show`](session_show.md) — what one session holds, every compose project at once.
