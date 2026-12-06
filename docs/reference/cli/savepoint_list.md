---
title: arcave savepoint list
description: List the environment's committed arcave savepoints, and the hidden safety snapshots a rollback commits.
keywords: [arcave savepoint list, savepoints, safety snapshot, docker compose]
---

import Tabs from '@theme/Tabs';
import TabItem from '@theme/TabItem';

# arcave savepoint list

Prints the committed savepoints of the compose project, in the session the command works in, as a JSON array.

```text title="Synopsis"
arcave savepoint list [flags]
```

It reads the store, stops nothing, changes nothing and takes no lock, so it runs while another arcave command holds the project. Only **committed** savepoints appear: a capture killed before its record was written left data no record names, and nothing lists it or puts it back.

## Flags

| Flag | Default | Description |
|---|---|---|
| `--include-safety-snapshots` | `false` | Also list the safety snapshots a rollback takes of the live state; rolling back to one by id undoes that rollback. |
| `--sort` | `desc` | Order by age: `desc` lists the newest first, `asc` the oldest. Any other value is refused. |

Global flags apply — see [the CLI reference](index.md#global-flags).

## Order

The array is **newest first**; `--sort asc` lists the oldest first. An id is a UUIDv7 — its leading digits are the capture's millisecond — so the order by age is the order by id.

```shell title="The newest savepoint"
arcave savepoint list | jq -r '.[0].id'
```

## Safety snapshots are hidden

A safety snapshot is an ordinary savepoint carrying the label `arcave-safety-snapshot: "true"`. The label hides it from this listing and from every scanning selector — `latest`, a name lookup, `--retain-recent`, `--retain-for`, `--before-date`. An explicit id still reaches one, in `rollback` and in `savepoint remove`, whether or not this flag was passed.

It is hidden because it is not a state you chose to keep. It is the last copy of that rollback's pre-rollback state, and stays until [`arcave gc`](gc.md) retires it; this flag is how you find its id, to undo the rollback or to remove it. See [the safety snapshot](../../internals/guarantees.md#the-safety-snapshot).

```shell title="The safety snapshots, and the rollback each was taken before"
arcave savepoint list --include-safety-snapshots \
  | jq -r '.[] | select(.labels."arcave-safety-snapshot" == "true") | "\(.id)  before rollback to \(.taken_before_rollback_to | if .name != "" then .name else .id end)"'
```

## Output

<Tabs groupId="output">
<TabItem value="terminal" label="Terminal" default>

```shell
arcave savepoint list
```

```text title="stdout"
NAME              ID                                    CREATED           VOLUMES  LAYERS  STORED  NOT COVERED
before-migration  019e843e-1650-7000-8000-000000000000  2026-06-01 19:41  1        2       173 MB  1
```

</TabItem>
<TabItem value="json" label="JSON">

```shell
arcave savepoint list --format json
```

```json title="stdout"
[
  {
    "id": "019e843e-1650-7000-8000-000000000000",
    "name": "before-migration",
    "description": "before the v2 schema",
    "created_at": "2026-06-01T19:41:12.123456789Z",
    "provider": "compose",
    "summary": { "units": [ … ], "notices": [ … ] },
    "detail": { … the provider's … }
  }
]
```

</TabItem>
</Tabs>

On a terminal, one row per savepoint: what it captured, what it added to the store, and how many things it does not cover — its `summary.notices`, spelled out by [`savepoint create`](savepoint_create.md#output). In the JSON each element is the whole record, exactly as `savepoint create` printed it — `summary` and the compose provider's `detail` included. An empty store prints `No savepoints.` on a terminal, `[]` in JSON.

With `--include-safety-snapshots`, a safety snapshot is listed among the others, named on a terminal by the rollback it was taken before and marked `(safety)`; in the JSON it carries its label, an empty `name`, and `taken_before_rollback_to` — the savepoint that rollback went to, by id and by the name it had then:

<Tabs groupId="output">
<TabItem value="terminal" label="Terminal" default>

```shell
arcave savepoint list --include-safety-snapshots
```

```text title="stdout"
NAME                                          ID                                    CREATED           VOLUMES  LAYERS  STORED   NOT COVERED
before rollback to before-migration (safety)  019e8491-04c8-7000-8000-000000000000  2026-06-01 21:22  1        2       3.9 MB   1
before-migration                              019e843e-1650-7000-8000-000000000000  2026-06-01 19:41  1        2       173 MB   1
```

</TabItem>
<TabItem value="json" label="JSON">

```shell
arcave savepoint list --include-safety-snapshots --format json
```

```json title="stdout (each record trimmed)"
[
  {
    "id": "019e8491-04c8-7000-8000-000000000000",
    "name": "",
    "description": "",
    "labels": { "arcave-safety-snapshot": "true" },
    "taken_before_rollback_to": { "id": "019e843e-1650-7000-8000-000000000000", "name": "before-migration" },
    "created_at": "2026-06-01T21:22:37.009412Z",
    …
  },
  {
    "id": "019e843e-1650-7000-8000-000000000000",
    "name": "before-migration",
    "description": "before the v2 schema",
    "created_at": "2026-06-01T19:41:12.123456789Z",
    …
  }
]
```

</TabItem>
</Tabs>

A safety snapshot has no name: its `taken_before_rollback_to` names the savepoint that rollback was applying, by id and by the name it had then, so it always says which rollback it was taken before.

Each element of the JSON array:

| Field | Meaning |
|---|---|
| `id` | The savepoint's id, a UUIDv7: what `rollback` and `savepoint remove` take. |
| `name` | Its name, or `""`. Always `""` on a safety snapshot. |
| `description` | Its description, or `""`. |
| `labels` | Marks the record carries; `arcave-safety-snapshot: "true"` on a safety snapshot. Omitted when there are none. |
| `taken_before_rollback_to` | A safety snapshot's alone: `{id, name}` of the savepoint the rollback it was taken before went to. Omitted on any other savepoint. |
| `parent` | The savepoint the environment stood at when this one was taken: `{session: {id, name}, id, name}`. Omitted when nothing said: see [the savepoint record](../output.md#the-savepoint-record). |
| `created_at` | When it was captured, RFC 3339 with nanoseconds. |
| `provider` | The provider that took it: `compose`. |
| `summary` | `units` counts what it holds by kind, `size_bytes` and what it added to the store, `stored_bytes`; `notices` say what it does not hold — the terminal's `NOT COVERED` is their count. |
| `detail` | The provider's own body; the compose provider's is in [`detail`](../../providers/compose/output.md#detail). |

The record's fields as every command prints it: [the savepoint record](../output.md#the-savepoint-record).

## Errors

- **`config is not found`:** run `arcave init`.
- **`no compose project named`:** pass `-p`, or set `ARCAVE_COMPOSE_PROJECT_NAME`.
- **`load savepoint …: parse record`:** A savepoint record is corrupt: the store needs a look. A record an earlier arcave version or another provider wrote is skipped with a warning instead.
- **`invalid sort order`:** pass `desc` or `asc`.

Listing reaches no daemon, so a stopped daemon is no error. No savepoints is no error either: `No savepoints.`, or `[]`.

## Next step

[`arcave rollback`](rollback.md) — return the environment to one of them.
