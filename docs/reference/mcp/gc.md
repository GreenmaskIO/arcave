---
title: gc
description: "The gc MCP tool: its arguments, its default dry run, the report it returns, and its errors."
keywords: [arcave MCP, gc, AI agent, model context protocol]
---

# gc

Finds what no live savepoint of one session keeps alive, in the session's store and on the Docker daemon, and with `dry_run` `false` deletes it. **A dry run is the default**; the tool is marked destructive either way. It covers every compose project of the session, so it takes no `compose_project`.

Nothing calls it for you: call it after a rollback, or periodically. Every rollback leaves a safety snapshot; gc keeps each compose project's newest [`gc.safety_snapshots.retain_recent`](../configuration.md#gc) and deletes older ones, and with them the undo of those rollbacks. What only a deleted savepoint held goes on the next run, so a second run frees more. gc asks nothing before it deletes: call it with the default dry run first and show the user what will go.

## Arguments

| Argument | Type | Required | Description |
|---|---|---|---|
| `dry_run` | boolean | no | `true`, the default, only reports; `false` deletes. |
| `session` | string | no | The session to look in, by name or id. Omit for the session the server works in. |
| `kinds` | array of strings | no | The kinds of data to look at: `safety-snapshots`, and the provider's — the compose provider's (`savepoint-data`, `deduplicated-volumes`, `image-layers`, `upstream-images`, `restored-layers`) are in [What gc looks at](../../providers/compose/internals.md#what-gc-looks-at). Omit for every kind. |

## Result

The call:

```json title="tools/call"
{ "name": "gc", "arguments": { "dry_run": false } }
```

returns, as structured content:

```json title="result"
{
  "dry_run": false,
  "session": "019e83f0-2b10-7000-8000-000000000000",
  "reports": [
    {
      "data_kind": "image-layers",
      "collector": "oci-blobs",
      "compose_project": "myapp",
      "summary": { "found": 5, "bytes": 52454335, "skipped": 0, "unjudged": 0 },
      "detail": { "ops": [ … ], … },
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

| Field | Type | Meaning |
|---|---|---|
| `dry_run` | boolean | Whether this run only reported. |
| `session` | string | The id of the session looked in. |
| `reports` | array | One report per collector and compose project of the session; a daemon-level collector's has no `compose_project`. |
| `reports[].data_kind`, `reports[].collector` | string | The kind of data, as `kinds` names it, and the collector that found it. |
| `reports[].summary` | object | `found`, `bytes` (`null` when gc cannot say what deleting frees), `skipped` (held back), `unjudged` (could not be judged), and `aborted`, why the collector refused this scope, when it did. |
| `reports[].detail` | object | The collector's own body. `detail.ops` lists what a deleting run deletes, each with an `action`, a `target`, `bytes` and a `reason`; `delete-savepoint` (a safety snapshot, its record first) is arcave's action, the compose provider's are in [gc's report](../../providers/compose/internals.md#gcs-report). |
| `reports[].error` | string | Why the collector failed; then `detail` is `null`. Omitted when it did not. |
| `reports[].deletion` | object | What deleting the ops did: `deleted` (each target with the `bytes` it freed, `0` when already gone), `failed` (each with its `error`, and `interrupted: true` when the run's stop cut it short, so it may be partly deleted), `not_run` (ops never started) and `reclaimed` (what a restic prune freed beyond the ops). Absent in a dry run and on a report that failed or was aborted; empty on one that found nothing. |
| `savepoints` | array | What each dead savepoint alone frees, each `{compose_project, savepoint, found, bytes}`. Omitted when none is dead. |
| `total` | object | The reports added up: `found`, `bytes`, `bytes_complete` (`false` when any size is unknown), `skipped`, `unjudged`, `aborted`, `failed`; past a dry run also `deleted`, `delete_failed` and `not_run` (each omitted when zero) and `freed_bytes` (omitted when any freed size is unknown). |

**A partial run is still a result, not an error.** When something was left unjudged, aborted, failed, or not deleted, the tool returns the report as usual: `total.unjudged`, `total.aborted`, `total.failed`, `total.delete_failed` or `total.not_run` is above zero, and the reports say which and why. Call again to finish.

## Errors

- **A deleting run stops midway (the call was cancelled or the session's lock was lost):** `garbage collection stopped deleting: …`, **with the report as structured content** beside the error — read the report: `deletion.deleted` went, `deletion.failed` with `interrupted` may be partly deleted, `deletion.not_run` never started. Call again.
- **`kinds` names an unknown kind:** `invalid garbage collect request: unknown kind "layers"` — use the kinds listed above.
- **The default session is not created yet:** `no savepoint has been taken in the default session yet; take one with savepoint_create` — call `savepoint_create` first.
- **`session` names no session, or the session was removed meanwhile:** the text names `session not found` — call `session_list`.
- **Another arcave run holds the project lock:** `another arcave command is already running in this project: a session fork holds the lock for its whole copy, as does a savepoint or rollback for its run; retry when it finishes` — retry when it finishes.
- **Another operation holds the session's lock past the wait:** `session … is locked …: another arcave command, possibly on another machine sharing the store, works in this session; retry when it finishes` — retry when it finishes.
- **`dry_run` `false` while an interrupted rollback of the session stands:** `rollback to savepoint … was interrupted (…): …; call gc with dry_run, which still reports; recover by calling rollback with session …, compose_project … and ref …` — recover with the `rollback` call the text names first: its safety snapshot is the way back, and gc will not delete while the marker stands.
- **A dry run stopped while finding (cancelled, or the session's lock lost):** the cause alone, e.g. `session lock lost` — call again. Nothing was deleted.

The compose provider's errors: [`arcave gc`](../../providers/compose/troubleshooting.md#arcave-gc).

In the CLI: [`arcave gc`](../cli/gc.md).
