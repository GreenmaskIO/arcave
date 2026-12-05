---
title: Guarantees
description: Why a savepoint and a rollback can be trusted — the stop that makes a capture consistent, the record that commits it, the safety snapshot a rollback replays on failure, the marker an interrupted rollback leaves, and the locks that keep two commands apart.
keywords: [arcave guarantees, consistency, commit marker, safety snapshot, interrupted rollback, locks, docker compose]
---

# Guarantees

## The record is the commit marker

Each savepoint has a directory of its own, and the record inside it — `savepoint.json` — is what makes the savepoint exist. It is written **last**, after everything it names is stored, and deleted **first** when a savepoint is removed. That single ordering rule is what makes the whole thing safe to interrupt:

* A run killed before the record is written leaves data that no record names. `arcave savepoint list` does not show it, and nothing will ever restore it.
* A removal killed after the record is deleted leaves data that no record names — the same harmless state.
* There is **no** window in which a savepoint lists without its data behind it.

The consequence worth internalising: **on any failure the record is zero**. A half-finished capture is garbage no caller may address, so arcave does not repair it, does not resume it, and does not delete it either. It is named in the error and left for [`arcave gc`](../reference/cli/gc.md) — a failure path is the worst possible moment to start deleting data.

:::note
If a new savepoint's directory is not empty, arcave **refuses** the create rather than sweeping it. Only an interrupted run can have left objects there, and those objects are the last copy of whatever that run captured. They get named, not deleted.
:::

## The safety snapshot

Before a rollback overwrites anything, it takes an ordinary savepoint of the live state. It is not a separate tier or a separate store — it is a normal savepoint carrying the label `arcave-safety-snapshot`, with no name and a `taken_before_rollback_to` naming the savepoint being restored, by id and by the name it had then, hidden from `arcave savepoint list` unless you pass [`--include-safety-snapshots`](../reference/cli/savepoint_list.md), and rollback-able by id like any other.

If any step past the safety snapshot fails — a restore error, or services that never become healthy — arcave replays the safety snapshot through the very same backend instances that took it, and reports the original error. What the compose provider replays: [The safety snapshot's replay](../providers/compose/rollback_and_deployment.md#the-safety-snapshots-replay).

:::note
The revert runs on a context that ignores cancellation, with its own 10-minute budget. The Ctrl-C that aborted your rollback must not tear down the revert that is trying to save your environment.
:::

No rollback deletes its safety snapshot, whatever happens to it. The result of one that succeeds names it in `safety_snapshot`, and rolling back to that id undoes the rollback. When a revert fails it is the last copy of your pre-rollback state, and its id is printed.

Only [`arcave gc`](../reference/cli/gc.md) retires them, past the newest [`gc.safety_snapshots.retain_recent`](../reference/configuration.md#gc) of each compose project, and it runs only when you run it: until then every rollback leaves one more. `arcave savepoint remove <id>` drops one by hand.

[`rollback.safety_snapshot: false`](../reference/configuration.md#rollback), or `arcave rollback --no-safety-snapshot`, skips it whole, for a rollback that needs to be fast and has nothing worth keeping. Nothing can undo that rollback, and a failure has nothing to replay: arcave leaves the project as the failure found it, with the marker standing, until you run the same rollback again.

## The interrupted-rollback marker

A rollback writes the inflight marker before its first destructive write — the teardown — and clears it once the environment is consistent again. The marker carries the phase it died in, because the remedy differs, along with the savepoint being restored and the safety snapshot that undoes it.

The marker lives with the environment, not in the checkout: for a compose project, on the daemon — see [The interrupted-rollback marker on the daemon](../providers/compose/rollback_and_deployment.md#the-interrupted-rollback-marker-on-the-daemon).

`savepoint remove` and `session remove` do not read the marker. `gc` refuses to delete in the marker's session; a `--dry-run`, or a gc that cannot read the marker, is not refused.

| Phase | How far it got |
|---|---|
| `recreating` | From the teardown until the containers exist again. The volumes are still untouched. |
| `restoring` | Restoring volumes. The environment is partially overwritten. |
| `restore-done` | Volumes restored, but the project never came up cleanly. |
| `inconsistent` | The automatic revert itself failed. The safety snapshot is retained. |

While a marker stands, the next workflow that changes the compose project is **refused** — with one exception, the remedy, which is allowed through: a rollback to that marker's own safety snapshot, or, after a rollback that took none, a rollback to any savepoint of the session and compose project: there is no earlier state left to protect.

arcave does not finish a rollback it died in the middle of. Recovery is explicit and yours to drive — see [An interrupted rollback](../reference/interrupted_rollback.md#an-interrupted-rollback).

## An interrupted rollback is not finished for you

If a rollback is killed partway through, arcave refuses `up`, `down`, `savepoint create` and every rollback but the recovery until you recover. It doesn't resume on its own. `savepoint remove` and `session remove` don't read the marker and don't refuse, nor does `gc` when it cannot reach the daemon: they can delete the safety snapshot the recovery needs, so recover first. A rollback that took no safety snapshot — of a project that had no containers, or under `--no-safety-snapshot` — has none to go back to: you recover by running the same rollback again, or one to another savepoint. [An interrupted rollback](../reference/interrupted_rollback.md#an-interrupted-rollback) shows how to recover.

## One project at a time

Every command that changes something — `savepoint create`, `rollback`, `up`, `down`, `savepoint remove`, `arcave gc` (`--dry-run` included), and `session create`, `remove`, `set` and `unset` — holds a non-blocking file lock on `.arcave/lock`, bound to the project root. A second such run against the same project fails immediately rather than queuing behind the first: two workflows interleaving stop, capture and start on one compose project has no correct outcome. Commands that only read — `savepoint list`, `session list`, `session current` and `savepoint remove --dry-run` — take no lock and are never refused.

## One session at a time across hosts

`.arcave/lock` is visible only on its own machine, while a store on s3, Azure or SFTP can be shared by several. So `savepoint create`, `rollback`, `up`, `savepoint remove`, `session create --from` (on the source session), `session remove` and `arcave gc` also hold the session's lock in the store, `sessions/<session>.lock.json`, for as long as they run:

* A command that finds the lock held **waits up to 60 seconds** for it to be freed, then fails naming the holder: its operation, host and pid.
* The holder renews the lock every few seconds. A lock nobody renews for 30 seconds — its holder crashed or lost the store — is taken over; the holder itself stops before then.
* Before it commits — `savepoint.json`, `session.json` — or removes anything, a command checks the lock is still its own, and fails if it is not.

A command that only reads takes no session lock.

## One compose project at a time on its daemon

Neither lock above is shared by two checkouts, two sessions or two stores working on one compose project, and all of them meet on its Docker daemon. So `savepoint create`, `rollback`, `up` and `down` also hold the compose project's lock on the daemon, after the session's lock, and `arcave gc` takes it for each compose project whose restored layer tags it removes:

* The lock is an empty volume, `arcave-lock-<compose project>-<claim>`, labelled with its holder. It carries no compose label, so no survey, down or up of the compose project touches it.
* A command that finds it held **waits up to 60 seconds**, then fails naming the holder: its operation, host, pid, arcave project and session.
* The holder renews it every 5 seconds by creating a fresh volume. A lock whose newest volume is 30 seconds old by the daemon's clock is taken over; the holder itself stops at its next destructive step after 15 seconds without a renewal.
* Before the stop, before the inflight marker and before a down's drop, a command checks the lock is still fresh, and fails if it is not.

## Related docs

* [How arcave works](how_it_works.md) — the two flows these mechanisms sit in.
* [Interrupted rollback](../reference/interrupted_rollback.md) — what to do after an interrupted rollback.
* [Docker Compose provider](../providers/compose/overview.md) — what the compose provider does at each stage.
