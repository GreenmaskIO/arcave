---
title: up
description: "The up MCP tool: bringing the environment up from a savepoint where nothing of it is on the daemon, its arguments, result and errors."
keywords: [arcave MCP, up, AI agent, model context protocol]
---

# up

Brings the environment up from a savepoint: builds the compose project from what the savepoint recorded, writes its volumes and writable layers back, and starts it. It builds over **nothing**: while the Docker daemon holds any container or volume of the compose project, the call is refused before anything is written. A network holds no data and does not refuse it. No safety snapshot is taken, since there is nothing to keep.

To replace a running environment, call [`rollback`](rollback.md) instead: it keeps a safety snapshot that undoes it.

`force` is **destructive**: every container, volume and network of the compose project is dropped first, with no backup, volumes no savepoint holds included.

If the build fails, arcave removes what it created; a forced call has already dropped what was there. The tool is marked destructive.

## Arguments

| Argument | Type | Required | Description |
|---|---|---|---|
| `compose_project` | string | yes | The compose project to bring up, as `docker compose ls` names it. |
| `ref` | string | no | The savepoint: its id, its name, or the literal `latest`. Omit for the newest. Only an id reaches a safety snapshot, and an id never falls back to a name. |
| `session` | string | no | The session to work in, by name or id, for this call only. Omit for the session the server works in. |
| `force` | boolean | no | Drop every container, volume and network of the compose project first, with no backup. Use it after a `docker compose down` that left named volumes, when what they hold is not wanted. |
| `wait_timeout` | string | no | How long to wait for the services to become healthy after the start, as a duration: `2m`, `90s`, `1h30m`. Omit for the project's [`compose.wait_timeout`](../../providers/compose/configuration.md#compose), `2m` by default. A start that misses it fails the call. |

## Result

The call:

```json title="tools/call"
{ "name": "up", "arguments": { "compose_project": "myapp", "ref": "before-migration", "force": true } }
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
  "discarded": {
    "containers": ["myapp-app-1", "myapp-db-1"],
    "volumes": ["myapp_pgdata"],
    "networks": ["myapp_default"]
  }
}
```

| Field | Type | Meaning |
|---|---|---|
| `rolled_back_to` | object | The savepoint record that was built, whole: see [the savepoint record](../output.md#the-savepoint-record). |
| `restored` | object | What was put back. `units` counts it by kind; `size_bytes` and `stored_bytes` are `0`, since a build stores nothing. `notices` are warnings, the severe first, each a `message`, a `hint` when there is something to do, and `severe: true` on the ones that mean data is gone; omitted when there are none. |
| `detail` | object | The provider's own body, which arcave does not interpret; the compose provider's is in [`up`](../../providers/compose/output.md#up). |
| `discarded` | object | What `force` dropped first, as read before the drop, by Docker name: `containers`, `volumes`, `networks`. An anonymous volume goes with its container and is not listed. Omitted when the daemon held nothing of the compose project. |

There is no `safety_snapshot`: `up` takes none.

## Errors

A refused or failed call is a tool error whose text reads as below.

- **The daemon holds containers or volumes of the compose project:** `the daemon holds the compose project already: containers myapp-app-1, myapp-db-1; volumes myapp_pgdata; pass force to drop all of it first, with no backup; the rollback tool replaces a running environment and keeps a safety snapshot` — call `rollback` to replace the running environment, or call again with `force` if what is there is not wanted. Nothing was written.
- **`latest` or no `ref`, and the session holds no savepoints:** `finding savepoint "latest": no savepoints exist; start the compose project with 'docker compose up -d', then call savepoint_create` — ask the user to start the compose project, then call `savepoint_create`.
- **No savepoint has that id or name:** `finding savepoint "clean": savepoint not found: clean` — call `savepoint_list`; `include_safety_snapshots` to see safety snapshots.
- **Several savepoints have that name:** `finding savepoint "clean": 2 savepoints are named "clean"; name one by id instead: 019e843e-…, 019e8488-…` — call again with one of the ids.
- **`wait_timeout` is not a duration:** `wait_timeout "5": want a unit-bearing value like 2m, 90s or 1h30m` — call again with a unit.
- **The default session is not created yet:** `no savepoint has been taken in the default session yet; take one with savepoint_create` — call `savepoint_create` first.
- **`session` names no session:** the text names `session not found` — call `session_list`.
- **Another arcave run holds the project lock:** `another arcave command is already running in this project: a session fork holds the lock for its whole copy, as does a savepoint or rollback for its run; retry when it finishes` — retry when it finishes.
- **An interrupted rollback's marker stands, `force` or not:** `require no inflight: rollback to savepoint 019e843e-… was interrupted (restoring): …; recover by calling rollback with session …, compose_project myapp and ref 019e8491-…` — make the call the text names: recovering is `rollback`'s.
- **Something outside the compose project holds a volume a forced call drops:** `the daemon still holds the compose project after its drop: volumes myapp_pgdata: …; stop or remove what holds them, then call it again` — ask the user to stop or remove the holder, then call again.
- **The build or the start fails, or the call is interrupted:** `up failed: …`; interrupted, `up failed: interrupted: context canceled` — arcave removed what it created; if it could not, the text ends `; what it created could not be removed: …`. A failure once volumes were being restored leaves the interrupted-rollback marker standing: the next call names the recovery, a `rollback` to any savepoint of the session and compose project. A health check slower than `wait_timeout` is the usual cause of a failed start: call again with a longer one.

The compose provider's own errors: [`arcave up`](../../providers/compose/troubleshooting.md#arcave-up).

In the CLI: [`arcave up`](../cli/up.md).
