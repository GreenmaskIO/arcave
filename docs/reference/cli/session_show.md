---
title: arcave session show
description: Show one arcave session and its committed savepoints, grouped by compose project.
keywords: [arcave session show, session, savepoints, safety snapshot, docker compose]
---

import Tabs from '@theme/Tabs';
import TabItem from '@theme/TabItem';

# arcave session show

One session and its committed savepoints, grouped by compose project — every compose project of the session at once, so it takes no `-p`.

```text title="Synopsis"
arcave session show [<id|name>|current|latest]
```

The session is the one the argument names — by id or name, `latest` for the newest; without one, or with `current`, the session a command works in ([Naming the session a command works in](session.md#naming-the-session-a-command-works-in)), its title naming the flag or the variable when one of them overrides the current session, and a line naming the session it hides. The argument outranks `--session`, which still marks the current session; one naming no session marks none, with a warning on stderr, as in [`session list`](session_list.md).

Compose projects come by name, and each one's savepoints newest first, in the columns of [`savepoint list`](savepoint_list.md), safety snapshots among them, each named by the rollback it was taken before and marked `(safety)`. It reads the store alone — no daemon, no lock — and writes nothing.

## Output

```shell
arcave session show feat/add-new-table
```

<Tabs groupId="output">
<TabItem value="terminal" label="Terminal" default>

```text title="stdout"
Session feat/add-new-table · 019a0c2f-4a6d-7e4b-9a2c-1d5e8b7a4c31 · current
  Created    2026-10-10 12:00 (2h 05m ago)
  From       00000000-0000-0000-0000-000000000001
             baseline
  Savepoints 3 (+1 safety)

blog
  NAME  ID                                    CREATED           VOLUMES  LAYERS  STORED   NOT COVERED
  init  019a0c30-1b2c-7d3e-8f40-5a6b7c8d9e01  2026-10-10 12:10  1        0       48.0 MB  -

shop
  NAME                              ID                                    CREATED           VOLUMES  LAYERS  STORED   NOT COVERED
  before rollback to seed (safety)  019a0c4b-4e5f-7061-b273-8d9e0f1a2b34  2026-10-10 13:20  2        1       1.25 GB  -
  before-migration                  019a0c3a-2c3d-7e4f-9051-6b7c8d9e0f12  2026-10-10 12:55  2        1       1.20 GB  -
  seed                              019a0c31-3d4e-7f50-a162-7c8d9e0f1a23  2026-10-10 12:15  2        1       1.10 GB  -
```

`Savepoints` counts the session's savepoints, its safety snapshots apart. An empty session prints `No savepoints in this session yet.` below its header.

</TabItem>
<TabItem value="json" label="JSON">

```json title="stdout"
{
  "session": {"id": "019a0c2f-4a6d-7e4b-9a2c-1d5e8b7a4c31", "name": "feat/add-new-table",
              "created_at": "2026-10-10T12:00:00Z", "from": {"session": "00000000-0000-0000-0000-000000000001"}},
  "current_source": {"source": "pointer"},
  "from": {"id": "00000000-0000-0000-0000-000000000001", "name": "baseline"},
  "savepoint_count": 3,
  "safety_snapshot_count": 1,
  "compose_projects": [
    {"compose_project": "blog", "savepoints": [ … ]},
    {"compose_project": "shop", "savepoints": [ … ]}
  ],
  "checked_at": "2026-10-10T14:05:00Z"
}
```

</TabItem>
</Tabs>

| Field | Meaning |
|---|---|
| `session` | The session's record: `id`, `name`, `created_at` (omitted for `baseline`), `from` (omitted for one created empty). |
| `current_source` | Present only when this is the current session: what named it, as [`session current`](session_current.md) prints it. |
| `from` | The session it was forked from, by `id` and the `name` it carries now — `""` for a source without a name or since removed, and the text output then prints its id alone. Omitted for a session forked from none. |
| `savepoint_count` | Its savepoints, safety snapshots not counted. |
| `safety_snapshot_count` | Its safety snapshots. |
| `compose_projects` | One entry per compose project, by name: `compose_project` and its `savepoints`, newest first, each the whole [savepoint record](../output.md#the-savepoint-record). `[]` for an empty session, never `null`. |
| `checked_at` | RFC 3339: when the store was read; the text output counts ages to it. |

## Errors

- **`session not found`:** check `arcave session list`.
- **`… sessions are named …`:** name it by id.
- **`the current session no longer exists`, `the current-session pointer cannot be read`:** name a session, or `arcave session unset`, or `arcave session set <session>`.

## Next step

[`arcave rollback`](rollback.md) — return the environment to a savepoint of the session you are in.
