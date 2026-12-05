---
title: How arcave works
description: The arcave savepoint and rollback mechanism end to end — what a savepoint covers, why the project is stopped, how the record commits, how a rollback rebuilds the project, and what the automatic safety snapshot guarantees.
keywords: [arcave architecture, savepoint mechanism, docker volume snapshot, rollback, safety snapshot, docker compose, Open-Source, Greenmask]
---

# How arcave works

## You, arcave and the environment

You are between two things: the savepoints arcave keeps, and the live state of the environment. Every arcave command moves state across that gap. `savepoint create` reads the live state into a savepoint. `rollback` writes a savepoint back into the environment. `session create --from` stays on arcave's side: it copies a session's savepoints into a new session and leaves the environment alone, so a fork is deployed by a `rollback` inside it.

```mermaid
sequenceDiagram
    participant S as arcave (savepoints)
    participant U as user
    participant D as docker daemon (live state)

    U->>D: docker compose up, seed the data
    Note over D: the project runs on real data

    U->>S: arcave savepoint create v1.0
    S->>D: stop the services
    D-->>S: dump volumes, container filesystems, images, compose spec
    Note over S: session baseline, savepoint v1.0
    S->>D: start the services

    U->>S: arcave session create --from=baseline --name=feat/add-new-table
    Note over S: session feat/add-new-table, baseline copied in
    U->>S: arcave session set feat/add-new-table
    Note over S: the commands below work in feat/add-new-table
    U->>S: arcave rollback v1.0
    S->>D: restore volumes, layers and spec
    Note over D: the project runs on v1.0

    U->>D: write code, run a migration, let an agent work
    Note over D: the state diverges
    U->>S: arcave savepoint create step-1
    Note over S: savepoint step-1

    U->>S: arcave rollback step-1
    S->>D: restore volumes, layers and spec
    Note over D: back to what savepoint step-1 recorded
```

The fork on that diagram is a **session** — an independent line of savepoints. [Sessions](../concepts/sessions.md) has that half.

## The savepoint flow

```text title="arcave savepoint create before-migration"
 1.  Claim the project lock, then the session's lock in the store
 2.  Refuse a name another savepoint already carries
 3.  Inspect and plan — the provider reads the environment and resolves what to capture
 4.  Hold — the provider holds the environment still
 5.  Write heartbeat.json — in progress, kept fresh until the record
 6.  Capture — the provider stores the environment's data
 7.  Check the session's lock is still this run's, write savepoint.json — the commit
     marker, then mark heartbeat.json done
 8.  Release — the provider brings the environment back
```

The heartbeat says how the run that wrote a savepoint directory ended; a failed capture marks it failed. [`arcave gc`](../reference/cli/gc.md) does not read it: gc holds the session's lock, so a directory without a record is dead whatever its heartbeat says.

Steps 2 and 3 run **while the environment is still up**. What the compose provider does at each stage is in [The savepoint flow](../providers/compose/overview.md#the-savepoint-flow).

## The rollback flow

```text title="arcave rollback before-migration"
 1.  Claim the project lock, then the session's lock in the store
 2.  Resolve the savepoint record
 3.  Refuse if an interrupted rollback is marked
 4.  Prepare — the provider checks it can rebuild the savepoint
 5.  Safety snapshot of the live state
 6.  Write the inflight marker
 7.  Teardown — the provider takes the running environment apart
 8.  Build — the provider builds the environment the savepoint recorded
 9.  Restore — the provider writes the savepoint's data back
10.  Start — the provider starts the environment
11.  Reap — the provider removes what the teardown orphaned
12.  Clear the marker; the safety snapshot stays
```

Steps 2 through 4 run **while the environment is still up**. What the compose provider does at each stage is in [The rollback flow](../providers/compose/overview.md#the-rollback-flow).

## Related docs

* [Guarantees](guarantees.md) — why the stop, the record, the safety snapshot, the marker and the locks.
* [Docker Compose provider](../providers/compose/overview.md) — what the compose provider does at each stage.
* [Savepoints](../concepts/savepoints.md) — the vocabulary used above.
* [Getting started](../getting_started.md) — run the flow yourself.
* [Storage layout](storage_layout.md) — where the captures are written, if you need to look.
