---
title: Sessions
description: A session is an independent line of savepoints inside a project. Fork one off another and you have two lines of saved state — what that means, how the two lines stay independent, and how you deploy a fork.
keywords: [arcave sessions, branching, fork, savepoint, environment branching, docker compose, baseline, Open-Source, Greenmask]
---

# Sessions

A **session** is an independent line of savepoints inside a project. A session starts empty or as a copy of another session, and the lines do not mix. A session is stored state, not a running environment: one environment runs, and a rollback inside a session puts that session's state into it.

A session is also the lifetime everything below it dies with: deleting one deletes its savepoints and the data they name.

You start in `baseline`, the default session, which is why the diagrams below start in it; the first `arcave savepoint create` creates it — even one that then fails, which leaves it empty — and until then it does not exist. Creating a session does not switch you into it. A command works in the session you name with `--session` or `ARCAVE_SESSION`, by id or by name; when you name none, it works in the **current session**, and in `baseline` when no current session is set:

| Command | What it does |
|---|---|
| `arcave session set <session>` | Makes `<session>` the current one. |
| `arcave session current` | Shows the current session. |
| `arcave session show [<session>]` | Shows a session's savepoints, every compose project's at once. |
| `arcave session unset` | Goes back to `baseline`. |

The current session is recorded in `.arcave/current_session`, so it holds for this project directory on this host only. A current session that has since been deleted is an error, never a silent fall back to `baseline`, and deleting the current session takes `--force`, which also clears it.

A fork copies the session it starts from rather than sharing data with it. That is what keeps the two lines independent — nothing one of them writes can reach the other — and it is why a fork costs the size of the session it copies.

A session and a savepoint each carry an id and a name. An id is what the thing is, and arcave assigns it. A name is what you address it by, and you choose it. Both work as selectors: `--session`, `--from` and `rollback` take either one.

## Savepoints in a session

Bring the project up, get it to the state you want to keep, and save it. `arcave savepoint create v1.0` records the whole environment as one savepoint in the session you are working in — `baseline` on the diagram below.

```mermaid
%%{init: {"flowchart": {"wrappingWidth": 340}} }%%
flowchart LR
    U["docker compose up<br/>the project runs"] --> D["seed the data<br/>the project needs"]
    D --> C["arcave savepoint create v1.0"]
    C --> P(["sp_name: v1.0<br/>sp_id: 21"])
    subgraph s0["session — ses_id: 11, ses_name: baseline"]
        P
    end
```

## Fork and rollback

`arcave session create --from=baseline --name=feat/add-new-table` opens a second line beside `baseline`, holding a copy of everything `baseline` holds — every savepoint of every compose project, with the same ids and names, the safety snapshots, and the data they share. Nothing running is touched: the environment keeps running whatever it ran.

To start working on a state of the new line, roll back to it there: `arcave rollback --session=feat/add-new-table -p shop v1.0`. That is an ordinary rollback, safety snapshot included. The commands that follow name the session they work in. [`arcave session`](../reference/cli/session.md) has both in full.

```mermaid
%%{init: {"flowchart": {"wrappingWidth": 340}} }%%
flowchart LR
    subgraph sA["session — ses_id: 11, ses_name: baseline"]
        A1(["sp_name: v1.0<br/>sp_id: 21"]) -- "savepoint create v1.1" --> A2(["sp_name: v1.1<br/>sp_id: 22"])
    end
    sA --> F["arcave session create<br/>--from=baseline<br/>--name=feat/add-new-table"]
    F -- "copied in" --> sB
    B1 -- "rollback v1.0" --> E["the compose project<br/>running on what v1.0 recorded"]
    subgraph sB["session — ses_id: 12, ses_name: feat/add-new-table"]
        B1(["sp_name: v1.0<br/>sp_id: 21"]) ~~~ B2(["sp_name: v1.1<br/>sp_id: 22"])
        B1 -- "savepoint create step-1" --> B3(["sp_name: step-1<br/>sp_id: 23"])
    end
```

A savepoint id is unique within its session, not across sessions: the copy of `v1.0` is `21` on both lines. Every command resolves a savepoint inside the session it was given, so the two never meet.

```shell
arcave session create --from=baseline --name=feat/add-new-table
export ARCAVE_SESSION=feat/add-new-table   # or: arcave session set feat/add-new-table
arcave rollback -p shop v1.0
```

## Limits

### A fork copies the whole session

`session create --from` copies everything the source session holds, so it costs as much space and time as that session's `size_bytes`. Every other command that changes something in the project is refused until the copy is done; commands that only read still run.

## Reference

* [`arcave session`](../reference/cli/session.md) — the command, its flags and its errors.
* [`ARCAVE_SESSION`](../reference/environment_variables.md#arcave_session) — naming the session for a shell.
