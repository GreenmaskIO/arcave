---
title: Garbage collection
description: What arcave gc counts as alive and as garbage, the safety snapshots it retires, and why it runs only when you run it.
keywords: [arcave gc, garbage collection, safety snapshots, retention, shared store]
---

# Garbage collection

`arcave gc` deletes what no remaining savepoint uses and retires old safety snapshots. It runs only when you run it.

## How gc decides what is alive

A savepoint's status decides what it keeps alive. Whatever only a dead savepoint reaches is garbage. gc never judges an object by its age.

| Status | How gc tells | What it keeps alive |
|---|---|---|
| committed | The savepoint has its `savepoint.json`. | Everything it names. Safety snapshots count. |
| dead | No record. | Nothing. |

The one committed record gc deletes is a safety snapshot past [`gc.safety_snapshots.retain_recent`](../reference/configuration.md#gc): that retention is the one thing about what gc looks at that the config decides.

gc holds the session's lock for its whole run, and so does every command that writes a savepoint: `savepoint create`, the safety snapshot a rollback takes and `savepoint remove`. No capture runs while gc reads, so a directory with no record was left by a run that died, however young it is and whatever its `heartbeat.json` says.

## What gc looks at

A savepoint's record is the root that keeps data alive; the data is what hangs off it. One kind is arcave's, the rest the provider's — the compose provider's are in [What gc looks at](../providers/compose/internals.md#what-gc-looks-at).

| Kind | What it is | Garbage when |
|---|---|---|
| `safety-snapshots` | A rollback's [safety snapshot](rollback.md#safety-snapshot): its record and its directory. Newest by id, per compose project. | It is past the newest `gc.safety_snapshots.retain_recent`, 1 by default; `0` deletes every one. Rolling back to it can no longer undo its rollback. |

## How gc deletes

gc first looks with every collector, then picks the safety snapshots past the retention, and only then deletes what they found. Every finding is made before anything is deleted. The retired safety snapshots go last:

* `safety-snapshots`, compose project by compose project: each retired one, record first, then its directory. One whose directory fails to go is dead, and goes with `savepoint-data` on the next run.

gc deletes exactly the ops the report lists, by their `target`. A target already gone counts as deleted. A target it fails to delete is listed under the report's `deletion.failed`, and gc goes on with the next one. Before each report it deletes, it checks that it still holds the session's lock. A check that fails stops every deletion after it, which is counted under `not_run`. A report whose kind was aborted or failed deletes nothing. An object left unjudged doesn't keep the kind's ops from being deleted.

## Limits

#### gc on a shared store

The session's lock in the store is taken by writing it, waiting a second, and reading it back, because the stores arcave supports offer no write-if-absent. Two machines claiming it at the same moment can, rarely, both believe they hold it. For a capture that only costs a savepoint, but a gc that deletes could then remove a blob a capture on the other machine has just reused, and that savepoint would fail to roll back. Run `arcave gc` without `--dry-run` only while no other machine works in the session. `--dry-run` is safe anywhere.

#### Safety snapshots pile up between gc runs

Every rollback of a running project leaves a safety snapshot, and only a run of `arcave gc` retires them: nothing runs it for you. On `fullcopy`, each one is a full copy of the volumes until then. Run gc periodically, or right after a rollback, or turn them off with `rollback.safety_snapshot: false`.

A rollback that failed and reverted, or was interrupted before the teardown, leaves one too, and it counts toward the retention. Under `retain_recent: 1`, a gc after such a rollback retires the undo of the last rollback that did finish.

## Reference

* [Pruning savepoints](pruning_savepoints.md) — `savepoint remove` and gc step by step, with their output.
* [`arcave gc`](../reference/cli/gc.md) — the command, its flags and its report.
* [`gc`](../reference/configuration.md#gc) — the config key.
* [Internals](../providers/compose/internals.md) — what gc looks at and deletes for a compose project.
