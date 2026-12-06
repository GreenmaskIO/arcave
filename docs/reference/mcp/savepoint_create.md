---
title: savepoint_create
description: "The savepoint_create MCP tool: its arguments, the savepoint record it returns, and its errors, including a savepoint committed before its services came back."
keywords: [arcave MCP, savepoint_create, AI agent, model context protocol]
---

# savepoint_create

Captures a savepoint of the compose project's volumes, writable layers and images. The services are stopped for the capture and started again when it completes, so the call takes as long as the capture plus the restart. What a savepoint holds is in [Savepoints](../../concepts/savepoints.md).

## Arguments

| Argument | Type | Required | Description |
|---|---|---|---|
| `compose_project` | string | yes | The compose project, as `docker compose ls` names it. |
| `session` | string | no | The session to work in, by name or id, for this call only. Omit for the session the server works in. |
| `name` | string | no | A name to refer to the savepoint by. Unique among the compose project's savepoints in the session; it may not contain `/`, be `latest`, or be a savepoint id. Omit for an unnamed savepoint: the id is assigned either way. |
| `description` | string | no | What the savepoint is taken before. |
| `wait_timeout` | string | no | How long to wait for the services to become healthy after the restart, as a duration: `2m`, `90s`, `1h30m`. Omit for the project's [`compose.wait_timeout`](../../providers/compose/configuration.md#compose), `2m` by default. |

## Result

The call:

```json title="tools/call"
{ "name": "savepoint_create", "arguments": { "compose_project": "myapp", "name": "before-migration", "description": "before the v2 schema" } }
```

returns the savepoint record, as structured content:

```json title="result"
{
  "id": "019e843e-1650-7000-8000-000000000000",
  "name": "before-migration",
  "description": "before the v2 schema",
  "created_at": "2026-06-01T19:41:12.123456789Z",
  "provider": "compose",
  "summary": {
    "units": [
      { "kind": "volumes", "count": 1, "size_bytes": 40863232, "stored_bytes": 3919032 },
      { "kind": "layers", "count": 2, "size_bytes": 163009508, "stored_bytes": 20590 },
      { "kind": "images", "count": 2, "size_bytes": 671166325, "stored_bytes": 168795900 }
    ],
    "notices": [
      { "message": "worker has no volumes: only its writable layer is held" }
    ]
  },
  "detail": { … }
}
```

| Field | Type | Meaning |
|---|---|---|
| `id` | string | The savepoint's id, a UUIDv7. What `rollback` and `savepoint_remove` take. |
| `name` | string | The `name` passed, or `""`. |
| `description` | string | The `description` passed, or `""`. |
| `labels` | object | Marks the record carries; omitted on a savepoint this tool takes. |
| `taken_before_rollback_to` | object | A safety snapshot's alone; omitted on a savepoint this tool takes. |
| `parent` | object | The savepoint the environment stood at when this one was taken: `{session: {id, name}, id, name}`. Omitted when nothing said: see [the savepoint record](../output.md#the-savepoint-record). |
| `created_at` | string | When it was captured, RFC 3339 with nanoseconds. |
| `provider` | string | The provider that took it: `compose`. |
| `summary` | object | `units` counts what was captured by kind: `size_bytes` is what the savepoint holds, `stored_bytes` what it added to the store. `notices` say what the savepoint does **not** hold, the severe first, each a `message`, an optional `hint`, and `severe: true` on the serious ones; omitted when there are none. Tell the user about them before relying on the savepoint. |
| `detail` | object | The provider's own body; the compose provider's is in [`savepoint create`](../../providers/compose/output.md#savepoint-create). |

The record's fields as every tool returns it: [the savepoint record](../output.md#the-savepoint-record).

## Errors

A refused or failed call is a tool error whose text reads as below. A capture that fails before its record is committed leaves no savepoint, and the services are started again.

- **The savepoint committed, but the restart or a `post-capture` hook failed:** `savepoint 019e843e-… committed; bringing the project back: …` — **The savepoint exists and is safe to roll back to.** Report its id to the user and look at the compose project: its services may be stopped, paused or unhealthy. Do not take another savepoint.
- **Another savepoint carries the name:** `savepoint name is already taken: "before-migration" names savepoint 019e843e-…` — pick another name, or omit it.
- **The name is not allowed:** `invalid savepoint name "a/b": must not contain "/"`; `… "latest": is reserved`; `… must not be a savepoint id` — pick another name.
- **The daemon holds no container of the compose project:** `compose project "myapp": no containers found: bring the compose project up once, or name another project with the compose_project argument` — check `compose_project`, or have the user start the compose project.
- **`wait_timeout` is not a duration:** `wait_timeout "5": want a unit-bearing value like 2m, 90s or 1h30m` — call again with a unit.
- **`session` names no session:** the text names `session not found` — call `session_list`.
- **An earlier rollback of this compose project was interrupted:** `rollback to savepoint 019e843e-… was interrupted (restoring): volumes may mix states; recover by calling rollback with session …, compose_project myapp and ref 019e8491-…` — make the `rollback` call the text names first.
- **Another arcave run holds the project lock:** `another arcave command is already running in this project: a session fork holds the lock for its whole copy, as does a savepoint or rollback for its run; retry when it finishes` — retry when it finishes.
- **Another run, possibly on another machine sharing the store, holds the session's lock:** `session … is locked by …: another arcave command, possibly on another machine sharing the store, works in this session; retry when it finishes` — retry when it finishes.
- **An interrupted run left data where this capture would go:** `capturing the savepoint: capture directory is not empty: 019e843e-… holds 3 object(s), an interrupted run's remains; check what is there before removing it` — stop and tell the user.
- **The store became unreachable mid-capture:** the text names `heartbeat lost` and ends `; partial capture 019e843e-… is retained for a later gc` — nothing was committed. Have the user check the store.
- **The capture fails and the services cannot be started again:** `capturing the savepoint: …; the services were not resumed: …` — nothing was committed, and the compose project is left stopped: tell the user.

The compose provider's own errors: [`arcave savepoint create`](../../providers/compose/troubleshooting.md#arcave-savepoint-create).

In the CLI: [`arcave savepoint create`](../cli/savepoint_create.md).
