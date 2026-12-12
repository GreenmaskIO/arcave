---
title: arcave status
description: What runs for the environment — the savepoint a rollback deployed, its state, and a rollback in progress or interrupted.
keywords: [arcave status, deployment, rollback, health, drift, docker compose]
---

import Tabs from '@theme/Tabs';
import TabItem from '@theme/TabItem';

# arcave status

Shows what runs for the environment: which savepoint a rollback deployed, from which session and when, the state of what runs, and a rollback in progress or interrupted.

```text title="Synopsis"
arcave status -p <compose-project> [--session <session>] [flags]
```

`status` takes no lock, stops nothing and writes nothing, so you can run it in a loop, or beside a rollback in another terminal. It has no flags of its own; `-p`, `--session`, `--format` and `--progress` are [global](index.md#global-flags).

## Where the answer comes from

A rollback — or an [`up`](up.md) — marks what it deploys on the daemon, so `status` reads what is deployed — which savepoint, from which session, when — off the daemon alone: it answers even after the savepoint or its session is removed. How the compose provider marks it, and what it reports of containers recreated outside arcave, is in [`status`](../../providers/compose/output.md#status).

The store only adds to that: whether the deployed savepoint still exists, and, while it does, its description and what it left out. A store that cannot be read — unreachable, or opened with the wrong `encryption.key` — leaves the daemon's part whole: the result is printed and the command exits `1`.

`--session` names the session your commands work in, as everywhere. A `--session` that names no session fails the command, as it fails every other: the typo is yours to fix, not something `status` could not read. A current session (`arcave session set`) that was removed since only leaves the store's part out, and the command exits `1`. When the deployed savepoint is another session's, a warning says so. When another checkout of the same compose project, under another `project.name`, deployed it, a warning names that arcave project, and its savepoint is not looked up.

## The state

One word sums the environment up. `rollback-pending` is arcave's; every other word is the provider's — the compose provider's are in [States](../../providers/compose/output.md#states):

| `state` | When |
|---|---|
| `rollback-pending` | The [inflight marker](../../internals/guarantees.md#the-interrupted-rollback-marker) on the daemon names this compose project: a rollback is running, or was interrupted. `status` cannot tell the two apart. It is seen from any checkout or machine with the same `project.name` against that daemon. |

An unhealthy compose project is not an error: `status` exits `0` whatever the state, and `1` only when it could not read something.

## The head and the deployment

Two fields answer two questions. `deployment` says what the containers were built from: a rollback or an `up` stamps it on them, and nothing changes it until they are rebuilt. `head` says which savepoint the environment stands at: the one last taken of it, or last built into it. The next savepoint records it as its `parent`.

They differ, and rightly so, after a `savepoint create` over a rolled-back environment: `deployment` still names the rollback's target, `head` the new savepoint. Over an environment your own `docker compose up` built there is no `deployment` at all, and `head` is there from the first savepoint on. On a terminal the head has a line of its own only when it names another savepoint than the deployment does.

## What the warnings say

A warning states what is so, and ends with its code in brackets; the JSON carries the code as `code`. The code is stable, the wording is not: a script or an agent acts on the code. The codes below are arcave's own; the compose provider's are in [Warning codes](../../providers/compose/output.md#warning-codes). What to do about each is below, and on [the troubleshooting page](../troubleshooting.md#what-status-warns-of).

| Code | What happened | What to do |
|---|---|---|
| `rollback-pending` | The inflight marker stands: a rollback is running, or was interrupted. | Once no arcave command is running, recover as [the troubleshooting page](../interrupted_rollback.md#an-interrupted-rollback) says; `rollback_in_flight.recover` is the savepoint a rollback to recovers it. A rollback started while the other is still at work is refused, so trying is safe. |
| `store-unreadable` | The store could not be read; the result shows the daemon alone and the command exits `1`. | Check `storage` and `encryption.key`. |
| `head-marker-unreadable` | The head marker's volume on the daemon does not read; `head` is `null` and the command exits `1`. A `savepoint create` and a rollback warn of it and go through, the savepoint recorded without its parent. | Nothing: the next `savepoint create`, rollback or `up` replaces the volume. `docker volume rm` of the volume the message names does it now; it holds no data. |
| `head-session-gone` | The head marker names a session this arcave project's store does not hold: the store was removed and made anew, or the session was removed. `head` is `null`; the next savepoint records no parent. | Nothing: the next `savepoint create`, rollback or `up` replaces the marker. |
| `session-unresolved` | The session could not be resolved: the current session (`.arcave/current_session`) names a session removed since, or the sessions could not be listed. The message names the `--session` given, else the current session. | For a removed session, `arcave session unset`, or `arcave session set <session>`; for a listing that failed, as `store-unreadable`. |
| `inflight-marker-unreadable` | The inflight marker could not be read, so a rollback in progress or interrupted may go unseen; the command exits `1`. | Run `status` again; if it persists, check the daemon. |
| `deployed-savepoint-gone` | The deployed savepoint, or its whole session, was removed since — by `savepoint remove`, `session remove`, or a gc retiring a safety snapshot: no rollback can return to it. | `arcave savepoint create` keeps what runs now. |
| `other-arcave-project` | The deployed savepoint is another arcave project's: another checkout of this compose project, with another `project.name`. Its savepoint is not looked up. | Run `status` from that checkout. |
| `other-session` | The deployed savepoint is another session's than the one your commands work in. | `arcave session set <that session>` to work in it. |
| `safety-snapshot-deployed` | A rollback's undo runs: you rolled back to it, or a failed rollback put it back. | `arcave savepoint create` keeps what runs now. |

## Output

On a terminal, a summary: the compose project, its state and the deployed savepoint, then the provider's table and the warnings. In a script, or with `--format json`, one JSON object on stdout. Under `--progress json` the result is the one line `status` prints: it reports no progress.

<Tabs groupId="output">
<TabItem value="terminal" label="Terminal" default>

```shell
arcave status -p myapp
```

```text title="stdout"
myapp · running · savepoint before-migration (019e843e-1650-7000-8000-000000000000)
  session    baseline
  deployed   2026-11-07 14:02 (3h 12m ago)
  savepoint  taken 2026-11-06 19:41 (18h 33m ago)
             the schema before 0042

SERVICE  REPLICAS  STATE      UP      PORTS
db       1/1       healthy    3h 11m  127.0.0.1:5432→5432/tcp
web      2/2       running    3h 11m  0.0.0.0:8080→80/tcp
migrate  1/1       completed  —
```

</TabItem>
<TabItem value="json" label="JSON">

```shell
arcave status -p myapp --format json
```

```json title="stdout"
{
  "compose_project": "myapp",
  "checked_at": "2026-11-07T17:14:00Z",
  "state": "degraded",
  "session": { "id": "019e83f0-2b10-7000-8000-000000000000", "name": "baseline" },
  "deployment": {
    "deployed_at": "2026-11-07T14:02:11Z",
    "arcave_project": "myapp",
    "session": { "id": "019e83f0-2b10-7000-8000-000000000000", "name": "baseline" },
    "savepoint": {
      "id": "019e843e-1650-7000-8000-000000000000",
      "name": "before-migration",
      "created_at": "2026-11-06T19:41:00Z",
      "safety_snapshot": false,
      "description": "the schema before 0042"
    },
    "record": "found"
  },
  "rollback_in_flight": null,
  "head": {
    "session": { "id": "019e83f0-2b10-7000-8000-000000000000", "name": "baseline" },
    "savepoint": { "id": "019e843e-1650-7000-8000-000000000000", "name": "before-migration" },
    "operation": "rollback",
    "at": "2026-11-07T14:02:13Z"
  },
  "unreadable": [],
  "notices": [ { "code": "replica-recreated", "message": "web-2 was recreated outside arcave 34m ago …" } ],
  "detail": { … }
}
```

</TabItem>
</Tabs>

The description comes from the savepoint's record: with the savepoint removed, or the store unreadable, it is not shown. The table is the provider's; `savepoint list` shows what the savepoint holds. Warnings follow the table, the severe first, each ending in its code:

```text title="stdout"
Warnings (2)
  ! worker-1 exited with code 1 (out of memory) 3h 09m ago [replica-exited]
  ! web-2 was recreated outside arcave 34m ago (compose replaced myapp-web-2): the writable layer the rollback restored is gone; volumes are untouched [replica-recreated]
```

While an inflight marker stands, the summary names the rollback instead of the deployment:

```text title="stdout"
myapp · rollback in progress or interrupted · target 019e843e-1650-7000-8000-000000000000
  phase      restoring, since 2026-11-07 17:11 (3m ago)
  safety     01a188c9-0000-7000-8000-000000000002
```

With nothing running, the summary is one line and the session:

```text title="stdout"
myapp · absent
  session    baseline
```

| Field | Meaning |
|---|---|
| `compose_project` | The compose project asked about. |
| `checked_at` | When the daemon was read; every age is counted from it. |
| `state` | `rollback-pending` while an inflight marker names the compose project, else the provider's word: see [The state](#the-state). |
| `session` | The session your commands work in, `{id, name}` — only `name` while `baseline` is not created yet; `null` when it could not be resolved. |
| `deployment` | What arcave deployed; `null` when nothing it deployed runs. |
| `deployment.deployed_at`, `deployment.arcave_project`, `deployment.session` | When it was deployed, the arcave project whose store holds the savepoint, and the session it was rolled back from. Read off the daemon, so there when the store is not. |
| `deployment.savepoint` | `id`, `created_at`, `safety_snapshot`, and `name` unless it has none (a safety snapshot never has), read off the daemon; `description`, from the record, only when `record` is `found`. |
| `deployment.record` | Whether the deployed savepoint's session still holds it: `found`, `missing` (the savepoint or its session removed since) or `unreadable`. Absent when `arcave_project` is not the one the config names, whose store is not read. |
| `rollback_in_flight` | The inflight marker: `phase`, `session`, `target`, `safety` (left out when the rollback took none), `at`, and `recover`, the savepoint a rollback to recovers. `null` when none stands. |
| `head` | The savepoint the environment stands at, as [the head marker](../../providers/compose/internals.md#the-head-marker) of this arcave project names it: `session` (`{id, name}`), `savepoint` (`{id, name}`), `operation` — what brought it there: `create`, `rollback`, `up` or `revert` — and `at`. `null` when no marker stands, another arcave project wrote it, or it names a session this arcave project's store does not hold. See [The head and the deployment](#the-head-and-the-deployment). |
| `unreadable` | What could not be read, each `{source, error}`, `source` being `store`, `session`, `inflight-marker` or `head-marker`. Not empty exactly when the command exits `1` with a result. |
| `notices` | The warnings, each `{code, message, severe}`, the severe first. Act on `code`, never on `message`, whose wording may change. A status notice carries no `hint`. |
| `detail` | The provider's own body; the compose provider's is in [`status`](../../providers/compose/output.md#status). |

Every id in a status is whole.

## Exit codes

| Code | When |
|---|---|
| `0` | The status is whole, whatever the state of the compose project. |
| `1` | The store, the current session or the inflight marker could not be read (the result is printed first); or the daemon could not be read, `--session` names no session, or `-p` is missing. |
| `130` | Interrupted. |

## Next step

[`arcave rollback`](rollback.md) — put a savepoint back.
