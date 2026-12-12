---
title: arcave savepoint remove
description: Delete arcave savepoints by id, by name or by retention rules — keep the newest N, keep anything younger than a duration, drop everything before a timestamp — with a dry-run mode.
keywords: [arcave savepoint remove, retention, dry run, safety snapshot, docker compose]
---

import Tabs from '@theme/Tabs';
import TabItem from '@theme/TabItem';

# arcave savepoint remove

Deletes savepoints of the compose project, in the session the command works in, selected either by id or name, or by retention rules.

```text title="Synopsis"
arcave savepoint remove [id|name...] [flags]
```

## Flags

| Flag | Default | Description |
|---|---|---|
| `--retain-recent` | — | Keep the newest N savepoints and delete the rest; `0` keeps none. |
| `--retain-for` | — | Keep savepoints younger than this duration, e.g. `1w2d3h4m5s`. |
| `--before-date` | — | Delete savepoints created before this RFC3339Nano timestamp. |
| `--dry-run` | `false` | Report what would be deleted, and delete nothing. |

Global flags apply — see [the CLI reference](index.md#global-flags).

`--retain-for` accepts `w` and `d` beside Go's own units (`h`, `m`, `s`, `ms`…), combined. `--before-date` does not accept a bare date: it wants a full timestamp, `2026-06-01T00:00:00Z`.

## The two selection modes

**By id or name** — one or more as positional arguments, mixed freely. An argument that is a canonical UUID is an id; anything else is a name:

```shell
arcave savepoint remove 019e843e-1650-7000-8000-000000000000 before-migration
```

**By retention rule** — one or more of `--retain-recent`, `--retain-for`, `--before-date`:

```shell
arcave savepoint remove --retain-recent 5
```

The two cannot be mixed, and one of them is required. Both are refusals rather than defaults: a `remove` with nothing to go on would be a command that deletes everything by accident.

When several retention rules are combined, a savepoint survives if **any** one of them keeps it. `--retain-recent 5 --retain-for 30d` keeps the newest five *and* everything from the last thirty days; it does not intersect them.

`--retain-recent 0` and `--retain-for 0s` delete every savepoint of this compose project in the session the command works in. Other compose projects, other sessions and [safety snapshots](#which-savepoints-a-selector-reaches) are untouched. Look with `--dry-run` first.

## Which savepoints a selector reaches

| Selector | Reaches a safety snapshot? |
|---|---|
| An explicit id | **Yes** |
| An explicit name | No |
| `--retain-recent`, `--retain-for`, `--before-date` | No |

A scanning selector cannot delete the last copy of a pre-rollback state by accident. Neither does a name, as in [`rollback`](rollback.md). Removing a [safety snapshot](savepoint_list.md#safety-snapshots-are-hidden) here is always deliberate, by id; [`arcave gc`](gc.md) retires them by their own policy. Until you have confirmed the environment after a rollback, its safety snapshot is the last copy of the pre-rollback state: remove it only then.

```shell
arcave savepoint list --include-safety-snapshots
arcave savepoint remove 019e8491-04c8-7000-8000-000000000000
```

## Output

On a terminal, the final tree of the steps on stderr and a summary on stdout; in a script, or with `--format json`, JSON on stdout.

<Tabs groupId="output">
<TabItem value="terminal" label="Terminal" default>

```shell
arcave savepoint remove before-migration
```

```text title="stderr + stdout"
✔ savepoint.remove         1.0s
└── ✔ savepoint.drop  1/1  0.0s

Removed 1 savepoint:
  before-migration · 019e843e-1650-7000-8000-000000000000 · 2026-06-01 19:41
```

</TabItem>
<TabItem value="json" label="JSON">

```shell
arcave savepoint remove before-migration --format json
```

```json title="stdout"
{
  "dry_run": false,
  "removed": [
    {
      "id": "019e843e-1650-7000-8000-000000000000",
      "name": "before-migration",
      "description": "before the v2 schema",
      "created_at": "2026-06-01T19:41:12.123456789Z",
      "provider": "compose",
      "summary": { "units": [ … ], "notices": [ … ] },
      "detail": { … }
    }
  ]
}
```

</TabItem>
</Tabs>

| Field | Meaning |
|---|---|
| `dry_run` | `true` under `--dry-run`, when nothing was deleted. |
| `removed` | The savepoints deleted — or, under `--dry-run`, the ones that would be — oldest first. Each is the whole record: see [the savepoint record](../output.md#the-savepoint-record). `null` when the selection matched nothing. |

Under `--dry-run` the summary reads `Would remove 1 savepoint:`, and no tree is drawn. A selection that matches nothing is not an error: it prints `Nothing to remove.` on a terminal, `removed` is `null` in the JSON, and the exit code is `0`.

Deletion is permanent. It frees the savepoint's own directory; what it shares with other savepoints stays, and [`arcave gc`](gc.md) deletes what no remaining savepoint uses — for the compose provider, see [Shared blobs](../../providers/compose/internals.md#shared-blobs). Deleting the whole session gives everything back — see [`session remove`](session_remove.md).

## Errors

- **`cannot combine savepoint ids or names with …`:** pass ids or names, or retention rules — not both. `--retain-recent 0` is a rule.
- **`specify savepoint ids or names, or …`:** say what to remove.
- **`retain-recent must be zero or positive`, `retain-for must be zero or positive`:** drop the minus.
- **`invalid retain-for duration`:** use a duration: `24h`, `7d`, `2w`.
- **`invalid before-date timestamp`:** use RFC 3339: `2026-06-01T00:00:00Z`.
- **`savepoint(s) not found`:** fix the names it lists. Nothing is deleted.
- **`no savepoint has been taken in the default session yet`:** `baseline` is not created yet; `arcave savepoint create` creates it.
- **`… savepoints are named …`:** name it by id. Nothing is deleted.
- **`another arcave command is already running in this project`:** wait for it to finish. `--dry-run` takes no lock.
- **`session … is locked by …`:** another run, possibly on another machine sharing the store, works in this session: wait for it to finish. `--dry-run` takes no lock.

A removal deletes the record first and the data second, so one killed halfway leaves only data no record names, for `arcave gc`.

## Retention rules do not know which savepoint matters

A seeded `clean` baseline is deleted by `--retain-recent 5` as soon as five newer savepoints exist. A savepoint that has to survive indefinitely is removed around by id or name, never by a rule, or kept in a [session](session.md) of its own that the retention runs never name.

## Next step

[Storage layout](../../internals/storage_layout.md) — what a savepoint occupies, and what removing one frees.
