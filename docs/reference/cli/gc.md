---
title: arcave gc
description: Find and delete the garbage arcave leaves in the store and on the daemon.
keywords: [arcave gc, garbage collection, dry run, delete, savepoint data, deduplicated volumes, image blobs, restored layers]
---

import Tabs from '@theme/Tabs';
import TabItem from '@theme/TabItem';

# arcave gc

Finds what no live savepoint of a session keeps alive, and deletes it. The report covers the session's store, every compose project in it, and the daemon. `--dry-run` reports without deleting anything.

```text title="Synopsis"
arcave gc [--dry-run] [--session <session>] [--kind <kind>…] [flags]
```

**Nothing runs gc for you.** Run it periodically, or right after a rollback (`arcave rollback … && arcave gc`): every rollback leaves a safety snapshot, and this is what retires them.

gc deletes every kind of data it finds: the safety snapshots past [the retention](../configuration.md#gc), and the provider's kinds — the compose provider's are in [What gc looks at](../../providers/compose/internals.md#what-gc-looks-at). gc asks nothing before it deletes: run `arcave gc --dry-run` first to see what will go.

gc stops nothing. It holds the project lock for its whole run, so it refuses to run while another arcave command in the project is working. It also holds the session's lock in the store, which it waits for as every command does. gc works on one session: the one `--session` names, or the current one. It looks at every compose project in that session, so it refuses `-p`. It ignores `ARCAVE_COMPOSE_PROJECT_NAME`, which you may have exported for the savepoint commands.

## Flags

| Flag | Default | Description |
|---|---|---|
| `--dry-run` | `false` | Report the garbage without deleting it. |
| `--kind` | every kind | The kinds of data to look at: `safety-snapshots`, and the provider's — the compose provider's are in [What gc looks at](../../providers/compose/internals.md#what-gc-looks-at). Repeat the flag, or separate kinds with commas. |

Global flags apply — see [the CLI reference](index.md#global-flags).

## How gc decides

What gc counts as garbage is in [Garbage collection](../../concepts/garbage_collection.md); the kinds of data it looks at and the order it deletes in, for a compose project, are in [Internals](../../providers/compose/internals.md).

## Output

On a terminal, the summary adds the reports up by data kind, and its `Warnings` name what was held back, left unjudged, aborted or failed. In the JSON, stdout carries one report per collector for each compose project of the session, what each dead savepoint frees, and a total. Each report has a `summary` that every kind shares, and a `detail` specific to its kind. `detail.ops` lists the actions gc takes, or under `--dry-run` would take. An op's `action` is what deleting its target takes: `delete-savepoint` (a safety snapshot, its record first), and the provider's — the compose provider's are in [gc's report](../../providers/compose/internals.md#gcs-report). A run that deletes adds each report's `deletion`: what deleting those ops did. A dry run and a report that was aborted or failed carry none; a report that found nothing carries an empty one.

<Tabs groupId="output">
<TabItem value="terminal" label="Terminal" default>

```shell
arcave gc
```

```text title="stderr + stdout"
✔ gc            1.3s
├── ✔ gc.find   0.3s
└── ✔ gc.erase  0.0s

Garbage collected · session 019e83f0-2b10-7000-8000-000000000000
  DATA                  FOUND  SIZE      DELETED  FREED
  restored-layers       2      ?         2        ?
  savepoint-data        0      0 B       0        0 B
  upstream-images       0      0 B       0        0 B
  image-layers          5      52.5 MB   5        52.5 MB
  deduplicated-volumes  0      0 B       0        0 B
  safety-snapshots      0      0 B       0        0 B
  total                 7      52.5 MB+  7        52.5 MB+
```

</TabItem>
<TabItem value="json" label="JSON">

```shell
arcave gc --format json
```

```json title="stdout (trimmed)"
{
  "dry_run": false,
  "session": "019e83f0-2b10-7000-8000-000000000000",
  "reports": [
    {
      "data_kind": "image-layers",
      "collector": "oci-blobs",
      "compose_project": "myapp",
      "summary": { "found": 5, "bytes": 52454335, "skipped": 0, "unjudged": 0 },
      "detail": { "ops": [ … ], … the provider's … },
      "deletion": { "deleted": [ … ], "not_run": 0 }
    },
    …
  ],
  "savepoints": [
    { "compose_project": "myapp", "savepoint": "019e8491-04c8-7000-8000-000000000000", "found": 3, "bytes": null }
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

</TabItem>
</Tabs>

On the terminal, a size gc cannot tell is `?`. A total that adds up only some of its sizes is the known part with a `+`: `SIZE` when a report found sizes it cannot tell, `FREED` when some deletion freed an unknown amount. A `FREED` total with no known size at all is `?`. The JSON does not add up a partial total: `total.freed_bytes` is left out instead.

| Field | Meaning |
|---|---|
| `dry_run` | Whether the run only reported. |
| `session` | The id of the session looked in. |
| `reports` | One report per collector and compose project of the session; a daemon-level collector's has no `compose_project`. |
| `reports[].data_kind`, `reports[].collector` | The kind of data, as `--kind` names it, and the collector that found it. |
| `reports[].summary` | `found`, `bytes`, `skipped` (held back), `unjudged` (could not be judged), and `aborted`, why the collector refused this scope, when it did. |
| `reports[].detail` | The collector's own body; `detail.ops` are what a deleting run deletes. |
| `reports[].error` | Why the collector failed; then `detail` is `null`. Left out when it did not. |
| `reports[].deletion.deleted` | Each op deleted, or found already gone, with the `bytes` deleting it freed: `0` for one already gone. Left out when there is none. |
| `reports[].deletion.failed` | Each op gc failed to delete, with the error. `interrupted` is `true` when gc was stopping while it deleted the op, which may then be partly deleted. Left out when there is none. |
| `reports[].deletion.not_run` | How many ops gc started no deletion for: it was interrupted, or no longer held the session's lock. |
| `reports[].deletion.reclaimed` | What a deletion freed beyond its ops' own sizes: a restic repository's prune. Left out when there is none. |
| `savepoints` | What each dead savepoint alone frees: `compose_project`, `savepoint`, `found`, `bytes`. Left out when none is dead. |
| `total` | The reports added up: `found`, `bytes`, `bytes_complete`, `skipped`, `unjudged`, `aborted`, `failed`. |
| `total.deleted`, `total.delete_failed`, `total.not_run` | The reports' deletions added up. Left out when zero, and always in a dry run. |
| `total.freed_bytes` | What the deletions freed, `deletion.reclaimed` included. Left out in a dry run, and when any freed size is unknown. |

`bytes` is `null` when gc can't say how much would be freed — a retired `safety-snapshots` savepoint: what it holds is shared with other savepoints, and what only it held goes on the next run, so a second `arcave gc` frees more. `total.bytes_complete` is then `false`. The compose provider's reasons are in [gc's report](../../providers/compose/internals.md#gcs-report).

## Errors

- **`garbage collection was partial`:** the report, printed first, says what was left unjudged, aborted, failed or not deleted. Run gc again.
- **`garbage collection stopped deleting: …`:** interrupted, or the session's lock was lost, while deleting. The report, printed first, says what went; what was deleted stays deleted. Run gc again.
- **`invalid garbage collect request: unknown kind "…"`:** check `--kind`.
- **`gc works on a session, every compose project in it: drop -p/--project-name`:** drop `-p`.
- **`no savepoint has been taken in the default session yet`:** `baseline` is not created yet; `arcave savepoint create` creates it.
- **`session not found`:** `--session` names no session, or it was removed meanwhile.
- **`session lock lost`:** the session's lock was lost while gc was still finding; nothing was deleted. Run gc again.
- **`session … is locked by …`:** another command, possibly on another machine sharing the store, works in the session. Run gc when it finishes.
- **`another arcave command is already running in this project`:** wait for it to finish.
- **``rollback to savepoint … was interrupted (…): …; `arcave gc --dry-run` still reports; recover with `arcave rollback …` ``:** gc does not delete while an interrupted rollback of the session stands: its safety snapshot is the way back. Recover first, with the command the error names.

The compose provider's errors: [`arcave gc`](../../providers/compose/troubleshooting.md#arcave-gc).
