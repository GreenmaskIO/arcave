---
title: rollback
description: "The rollback MCP tool: its arguments, the result it returns, its errors and the safety snapshot that undoes it."
keywords: [arcave MCP, rollback, AI agent, model context protocol]
---

# rollback

Returns the environment to a savepoint. **Destructive:** every volume the savepoint covers is overwritten with its data, bind mounts (the user's own host folders) included, and a volume a service reaches through `subpath:` goes back whole. Whatever was written since the savepoint is gone. Services are stopped and started again.

When the compose project is running, the tool first takes a safety snapshot of the live state. If the rollback fails, arcave replays that snapshot by itself, so the environment is left as it was. The result's `safety_snapshot` names it, and calling `rollback` with that id undoes the rollback until a `gc` retires it.

A compose project with no containers, never started or taken down, is rebuilt from the savepoint with no safety snapshot. Named volumes it left behind are overwritten, and `leftover_volumes` names them; tell the user, since nothing can undo that.

## Arguments

| Argument | Type | Required | Description |
|---|---|---|---|
| `compose_project` | string | yes | The compose project, as `docker compose ls` names it. |
| `ref` | string | yes | The savepoint: its id, its name, or the literal `latest` (the newest). Only an id reaches a safety snapshot, and an id never falls back to a name. |
| `session` | string | no | The session to work in, by name or id, for this call only. Omit for the session the server works in. |
| `safety_snapshot` | boolean | no | Whether to take a safety snapshot first. Omit for the project's [`rollback.safety_snapshot`](../configuration.md#rollback), `true` by default. With `false` nothing can undo the rollback, and after a failure the project stays as it is, and refused, until the same rollback is called again. |
| `wait_timeout` | string | no | How long to wait for the services to become healthy after the start, as a duration: `2m`, `90s`, `1h30m`. Omit for the project's [`compose.wait_timeout`](../../providers/compose/configuration.md#compose), `2m` by default. A start that misses it counts as a failed rollback and is reverted. |

## Result

The call:

```json title="tools/call"
{ "name": "rollback", "arguments": { "compose_project": "myapp", "ref": "before-migration" } }
```

returns, as structured content:

```json title="result"
{
  "rolled_back_to": {
    "id": "019e843e-1650-7000-8000-000000000000",
    "name": "before-migration",
    "description": "before the v2 schema",
    "created_at": "2026-06-01T19:41:12.123456789Z",
    "provider": "compose",
    "summary": { "units": [ … ], "notices": [ … ] },
    "detail": { … }
  },
  "restored": {
    "units": [
      { "kind": "volumes", "count": 1, "size_bytes": 0, "stored_bytes": 0 },
      { "kind": "layers", "count": 2, "size_bytes": 0, "stored_bytes": 0 }
    ],
    "notices": [
      {
        "message": "the containers run on the savepoint's writable layers",
        "hint": "`docker compose up` of your compose file recreates them on its images and drops those layers"
      }
    ]
  },
  "detail": { … },
  "safety_snapshot": "019e8491-04c8-7000-8000-000000000000"
}
```

| Field | Type | Meaning |
|---|---|---|
| `rolled_back_to` | object | The savepoint record that was applied, whole: see [the savepoint record](../output.md#the-savepoint-record). A safety snapshot's has an empty `name` and carries `taken_before_rollback_to`, the savepoint the rollback it was taken before went to. |
| `restored` | object | What was put back. `units` counts it by kind; `size_bytes` and `stored_bytes` are `0`, since a restore stores nothing. `notices` are warnings, the severe first, each a `message`, a `hint` when there is something to do, and `severe: true` on the ones that mean data is gone; omitted when there are none. Read them before relying on the environment. |
| `detail` | object | The provider's own body, which arcave does not interpret; the compose provider's is in [`rollback`](../../providers/compose/output.md#rollback). |
| `safety_snapshot` | string | The id of the safety snapshot taken first: call `rollback` with it as `ref` to undo this rollback. Omitted when none was taken: the compose project had no containers, or `safety_snapshot` was `false`. |
| `leftover_volumes` | array of strings | The Docker names of volumes a compose project with no containers left behind, which this rollback overwrote with nothing to undo it. Omitted otherwise. |

## Errors

A refused or failed call is a tool error whose text reads as below. Everything that can refuse does so while the compose project is still up.

- **No savepoint has that id:** `finding savepoint "019e843e-…": savepoint not found: 019e843e-…` — call `savepoint_list`; `include_safety_snapshots` to see safety snapshots.
- **No savepoint has that name:** `finding savepoint "clean": savepoint not found: clean` — call `savepoint_list`.
- **Several savepoints have that name:** `finding savepoint "clean": 2 savepoints are named "clean"; name one by id instead: 019e843e-…, 019e8488-…` — call again with one of the ids.
- **`latest` or a name, and the session holds no savepoints:** `finding savepoint "latest": no savepoints exist` — call `savepoint_create` first.
- **`wait_timeout` is not a duration:** `wait_timeout "5": want a unit-bearing value like 2m, 90s or 1h30m` — call again with a unit.
- **The default session is not created yet:** `no savepoint has been taken in the default session yet; take one with savepoint_create` — call `savepoint_create` first.
- **`session` names no session:** the text names `session not found` — call `session_list`.
- **Another arcave run holds the project lock:** `another arcave command is already running in this project: a session fork holds the lock for its whole copy, as does a savepoint or rollback for its run; retry when it finishes` — retry when it finishes.
- **Another run, possibly on another machine sharing the store, holds the session's lock:** `session … is locked by …: another arcave command, possibly on another machine sharing the store, works in this session; retry when it finishes` — retry when it finishes.
- **An earlier rollback of this compose project was interrupted:** `require no inflight: rollback to savepoint 019e843e-… was interrupted (restoring): volumes may mix states; recover by calling rollback with session …, compose_project myapp and ref 019e8491-…` — make the call the text names; when it adds `or another savepoint`, a rollback to any savepoint of that session and compose project recovers too. Every other mutating call is refused until one succeeds.
- **The compose project has no containers, its volumes survive, and [`compose.leftover_volumes`](../../providers/compose/configuration.md#compose) is `refuse`:** `… compose project is not running but its volumes survive: myapp_pgdata` — ask the user: remove the volumes, or set `leftover_volumes: overwrite`. Nothing was created.
- **The safety snapshot fails:** `pre-rollback safety snapshot failed: …; partial capture 019e8491-… is retained for a later gc` — nothing changed; the services were started again. If they could not be, the text ends `; the services were not resumed: …`.
- **The rollback fails after that:** `rollback failed: …; reverted to the pre-rollback state` — the environment is as it was before the call. The safety snapshot stays until a `gc` retires it.
- **The rollback and its revert both fail:** `rollback failed: …; the revert failed: …` — stop and tell the user. The safety snapshot is kept: it is now the last copy of the pre-rollback state. The next call names the recovery.
- **It fails with `safety_snapshot` `false`:** `rollback failed: …` — nothing was cleaned up or started. Call the same rollback again, or one to another savepoint; any other mutating call is refused until then.
- **The call is cancelled before anything is torn down:** `interrupted: context canceled` — nothing changed. A safety snapshot already taken stays until a `gc` retires it.

The compose provider's own errors: [`arcave rollback`](../../providers/compose/troubleshooting.md#arcave-rollback).

In the CLI: [`arcave rollback`](../cli/rollback.md).
