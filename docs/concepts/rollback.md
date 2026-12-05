---
title: Rollback
description: A rollback returns the environment to a savepoint — the safety snapshot it takes first, undoing a rollback, and what a rollback does not do.
keywords: [arcave rollback, safety snapshot, undo rollback, interrupted rollback]
---

# Rollback

A **rollback** returns the environment to a savepoint.

## Safety snapshot

A **safety snapshot** is an ordinary savepoint that a rollback takes of the live state before overwriting it. Same store, same format, same record. It differs in exactly three ways: it has no name and carries `taken_before_rollback_to` — the savepoint the rollback went to, by id and by the name it had then —, it carries the label `arcave-safety-snapshot`, and that label hides it from `arcave savepoint list` and from every scanning selector — `latest`, a name lookup, `--retain-recent`, `--retain-for`, `--before-date`.

An explicit id still reaches it. That asymmetry is the point: rolling back to a safety snapshot by id undoes the rollback that took it. It stays until [`arcave gc`](../reference/cli/gc.md) retires it, past the newest few each compose project keeps, or you remove it by id. See [The safety snapshot](../internals/guarantees.md#the-safety-snapshot).

## Limits

### No point-in-time recovery

You can go back to a savepoint you took. You can't go back to an arbitrary moment in between: arcave reads no WAL or binlog and replays nothing.

### One environment at a time

A rollback replaces the project's state rather than starting a second copy beside it. Two savepoints can't run side by side, and arcave can't diff or merge them.

### A rollback puts back the project, not the outside world

A rollback restores what the savepoint holds. Anything outside the environment stays as it is: a cloud database, a webhook already sent, a message another system already consumed. Whether your services behave correctly after the rollback is up to them.

## Reference

* [`arcave rollback`](../reference/cli/rollback.md) — the command.
* [`rollback`](../reference/configuration.md#rollback) — the config key.
* [Interrupted rollback](../reference/interrupted_rollback.md) — recovering from a rollback that was killed partway through.
* [Rollback and deployment](../providers/compose/rollback_and_deployment.md) — how the compose provider rebuilds the project.
