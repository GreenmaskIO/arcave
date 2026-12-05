---
title: Session tools
description: "The seven session MCP tools — session_list, session_show, session_create, session_remove, session_current, session_set and session_unset — their arguments, results and errors."
keywords: [arcave MCP, session_create, session_list, session_set, AI agent, model context protocol]
---

# Session tools

The tools that list, create, remove and switch [sessions](../../concepts/sessions.md). None of them reaches the Docker daemon, and none takes `compose_project`: a session holds every compose project of the arcave project.

A call given no `session` works in the session the server was pinned to with `--session` or `ARCAVE_SESSION`, else in the current session (`.arcave/current_session`, shared with the user's own shell), else in `baseline`. The tools below that take `current` mean that session.

Errors several session tools share:

- **A call that means the current session, and it no longer exists:** `the current session no longer exists: 019a0c2f-…, named by .arcave/current_session; call session_unset or session_set` — call `session_unset` or `session_set`.
- **A call that means the current session, and its pointer cannot be read:** `the current-session pointer cannot be read…; call session_unset or session_set` — call `session_unset` or `session_set`.
- **`session_create`, `session_remove`, `session_set` or `session_unset` while another arcave run holds the project lock:** `another arcave command is already running in this project: a session fork holds the lock for its whole copy, as does a savepoint or rollback for its run; retry when it finishes` — retry when it finishes.

## `session_list`

Lists the arcave project's sessions, newest first; `baseline`, created by no one, comes last. Read-only, and takes no lock.

### Arguments

| Argument | Type | Required | Description |
|---|---|---|---|
| `all` | boolean | no | Also list the session directories without a record: forks still cloning, failed, or left incomplete. |
| `sort` | string | no | `desc` (the default) lists the newest first, `asc` the oldest. |

### Result

```json title="tools/call"
{ "name": "session_list", "arguments": {} }
```

```json title="result"
{
  "sessions": [
    {
      "id": "019a0c2f-4a6d-7e4b-9a2c-1d5e8b7a4c31",
      "name": "agent-work",
      "created_at": "2026-10-10T12:00:00Z",
      "from": { "session": "00000000-0000-0000-0000-000000000001" },
      "status": "ready",
      "current_source": { "source": "pointer" },
      "savepoint_count": 1,
      "safety_snapshot_count": 0,
      "compose_projects": ["myapp"],
      "size_bytes": 734003396
    },
    {
      "id": "00000000-0000-0000-0000-000000000001",
      "name": "baseline",
      "status": "ready",
      "savepoint_count": 2,
      "safety_snapshot_count": 0,
      "compose_projects": ["myapp"],
      "size_bytes": 734003200
    }
  ]
}
```

| Field | Type | Meaning |
|---|---|---|
| `sessions` | array | The sessions, in `sort` order; `[]` when there are none. The CLI prints this array bare; MCP structured output must be an object. |
| `sessions[].id` | string | The session's id. |
| `sessions[].name` | string | Its name, or `""`. A directory without a record has none: address it by id. |
| `sessions[].created_at` | string | RFC 3339. Omitted for `baseline` and for a directory without a record. |
| `sessions[].from` | object | `{"session": <id>}`, the session it was forked from. Omitted for one created empty. |
| `sessions[].status` | string | `ready` for a session you can work in. Under `all` also `cloning` (a fork is copying it, or died within the last 30 minutes), `failed` (a fork that failed, or went silent for 30 minutes), `incomplete` (an interrupted `session_remove`, or a directory arcave did not write) or `unknown` (its heartbeat could not be read, or reports another operation). |
| `sessions[].current_source` | object | Only on the session a call given no `session` works in: `{"source": …, "overrides": …}` as `session_current` returns it. |
| `sessions[].error` | string | Why a `failed` fork failed, or why an `unknown` directory could not be told. Omitted otherwise. |
| `sessions[].savepoint_count` | number | Its savepoints, safety snapshots not counted. |
| `sessions[].safety_snapshot_count` | number | Its safety snapshots. |
| `sessions[].compose_projects` | array | The compose projects it holds a savepoint of, by name. |
| `sessions[].size_bytes` | number | What its directory occupies in the store, shared image blobs and what removed savepoints left behind included: what `session_remove` frees and what `session_create` with it as `from` costs. |

### Errors

- **`sort` is neither `desc` nor `asc`:** `invalid sort order: "newest", want "desc" or "asc"` — call again with `desc` or `asc`.

## `session_show`

One session and its committed savepoints, grouped by compose project: compose projects by name, each one's savepoints newest first, safety snapshots among them. Read-only, takes no lock, and reads the store alone.

### Arguments

| Argument | Type | Required | Description |
|---|---|---|---|
| `session` | string | no | The session to show, by name or id, `latest` for the newest. Omit, or pass `current`, for the session a call given no `session` works in. |

### Result

```json title="tools/call"
{ "name": "session_show", "arguments": { "session": "agent-work" } }
```

```json title="result"
{
  "session": {
    "id": "019a0c2f-4a6d-7e4b-9a2c-1d5e8b7a4c31",
    "name": "agent-work",
    "created_at": "2026-10-10T12:00:00Z",
    "from": { "session": "00000000-0000-0000-0000-000000000001" }
  },
  "current_source": { "source": "pointer" },
  "from": { "id": "00000000-0000-0000-0000-000000000001", "name": "baseline" },
  "savepoint_count": 1,
  "safety_snapshot_count": 1,
  "compose_projects": [
    { "compose_project": "myapp", "savepoints": [ { "id": "019a0c4b-4e5f-7061-b273-8d9e0f1a2b34", … }, … ] }
  ],
  "checked_at": "2026-10-10T14:05:00Z"
}
```

| Field | Type | Meaning |
|---|---|---|
| `session` | object | The session's record: `id`, `name`, `created_at` (omitted for `baseline`), `from` (omitted for one created empty). |
| `current_source` | object | Present only when this is the session a call given no `session` works in; as `session_current` returns it. |
| `from` | object | The session it was forked from: `id`, and the `name` it carries now, `""` when it has none or was removed. Omitted for one created empty. |
| `savepoint_count` | number | Its savepoints, safety snapshots not counted. |
| `safety_snapshot_count` | number | Its safety snapshots. |
| `compose_projects` | array | One entry per compose project, by name: `compose_project`, and `savepoints`, newest first, each the whole [savepoint record](../output.md#the-savepoint-record). `[]` for an empty session, never `null`. |
| `checked_at` | string | RFC 3339: when the store was read. |

### Errors

- **No session has that name or id:** `session not found: "agent-wrok"` — call `session_list`.
- **Several sessions have that name:** `2 sessions are named "agent-work"; name the session by id instead: 019a0c2f-…, 019a0c31-…` — call again with one of the ids.

## `session_create`

Creates a session: empty, or with `from` a copy of another session, every compose project, savepoint and the data they name. The copy keeps each savepoint's id and name. It costs the source's `size_bytes` in time and space, and holds the project lock for its whole copy: every other mutating tool fails with the lock error until it is done.

A fork touches no container, and the new session does not become the current one. To run the forked state, call `session_set` (or pass `session` to each call), then `rollback` to one of its savepoints.

### Arguments

| Argument | Type | Required | Description |
|---|---|---|---|
| `name` | string | no | A name for the session, unique within the arcave project. Not blank, and not `current` or `latest`. |
| `from` | string | no | The session to copy, by name or id; `current` for the session a call given no `session` works in, `latest` for the newest. Omit for an empty session. |

### Result

```json title="tools/call"
{ "name": "session_create", "arguments": { "name": "agent-work", "from": "baseline" } }
```

```json title="result"
{
  "id": "019a0c2f-4a6d-7e4b-9a2c-1d5e8b7a4c31",
  "name": "agent-work",
  "created_at": "2026-10-10T12:00:00Z",
  "from": { "session": "00000000-0000-0000-0000-000000000001" }
}
```

| Field | Type | Meaning |
|---|---|---|
| `id` | string | The new session's id. |
| `name` | string | Its name, or `""`. |
| `created_at` | string | RFC 3339. |
| `from` | object | `{"session": <id>}`, the session it was copied from. Omitted for an empty session. |

### Errors

- **The name is taken:** `session name is already taken: "agent-work"` — pick another name.
- **The name is another session's id:** `session name is already taken: "019a0c2f-…" is the id of session "agent-work"` — pick another name.
- **The name is blank or reserved:** `invalid session name "current": reserved, it names a session by its role` — pick another name.
- **`from` names no session:** `session not found: "basline"` — call `session_list`.
- **The copy fails or is interrupted:** `fork into sessions/019a0c2f-…: …; the partial session is not committed; its tree is left in the store` — no session was created. `session_list` with `all` shows the directory as `failed`; `session_remove` with its id gives the space back.

## `session_remove`

Deletes a session and every savepoint it holds, permanently. A compose project running from it is left as it is: only the savepoints go.

`baseline` cannot be deleted; with `force` it is emptied instead. The current session, and the one the server is pinned to, are refused without `force`; with it, a removed current session clears `.arcave/current_session`, so calls given no `session` work in `baseline` again. A directory without a record (`failed`, `incomplete`, `cloning` or `unknown` in `session_list` with `all`) is removed by its id.

### Arguments

| Argument | Type | Required | Description |
|---|---|---|---|
| `session` | string | yes | The session to remove, by name or id; a directory without a record by id only. |
| `force` | boolean | no | Also empty `baseline`, remove the current or the pinned session, or a directory still `cloning` or `unknown`. |

### Result

```json title="tools/call"
{ "name": "session_remove", "arguments": { "session": "agent-work" } }
```

```json title="result"
{ "session": "019a0c2f-4a6d-7e4b-9a2c-1d5e8b7a4c31", "removed": true, "freed_bytes": 734003396 }
```

| Field | Type | Meaning |
|---|---|---|
| `session` | string | The id of the session removed. |
| `removed` | boolean | `true` when it went. |
| `freed_bytes` | number | Its `size_bytes`, measured just before it went. |
| `notices` | array | Omitted unless the removal left something to act on: a removed current session whose pointer could not be cleared, `{"message": "the deleted session … is still the current one: the pointer could not be cleared: …"}`. Call `session_unset`. |

### Errors

- **No session has that name or id:** `session not found: "agent-wrok"` — call `session_list`, with `all` for directories without a record.
- **`session` is empty:** `no session named` — name one.
- **`session` is `current` or `latest`:** `current and latest name a session to show or copy, never the session a command works in: "current"` — name it by name or id.
- **`baseline`, without `force`:** `the default session cannot be deleted; pass force to empty it, every savepoint it holds included` — pass `force` only to empty it.
- **The current session, without `force`:** `session is the current session: 019a0c2f-…; switch with session_set or session_unset first, or pass force to delete it anyway` — switch away first, or pass `force`. On a pinned server the fix reads `pass force to delete it anyway`.
- **The pinned session, without `force`:** `session is the current session: 019a0c2f-… is the session this MCP server is pinned to; …` — pass `force`.
- **A directory still `cloning`, without `force`:** `session is still being cloned: 019a0c2f-…'s heartbeat is younger than its stale age; if no fork is running, pass force to delete it` — pass `force` only if no fork is running.
- **A directory `unknown`, without `force`:** `session tree status is unknown: 019a0c2f-…: …; if nothing is writing it, pass force to delete it` — pass `force` only if nothing writes it.
- **The removal stops partway:** `deleting session 019a0c2f-…: …; the session is partly removed; call session_remove again with the session id to remove the rest` — call again with the id.
- **Another command works in that session:** `… session is locked: another arcave command, possibly on another machine sharing the store, works in this session; retry when it finishes` — retry when it finishes.

## `session_current`

The session a call given no `session` works in, and what named it. Read-only.

### Arguments

None.

### Result

```json title="tools/call"
{ "name": "session_current", "arguments": {} }
```

```json title="result"
{
  "id": "019a0c2f-4a6d-7e4b-9a2c-1d5e8b7a4c31",
  "name": "agent-work",
  "created_at": "2026-10-10T12:00:00Z",
  "from": { "session": "00000000-0000-0000-0000-000000000001" },
  "current_source": { "source": "flag", "overrides": { "id": "00000000-0000-0000-0000-000000000001", "name": "baseline" } }
}
```

| Field | Type | Meaning |
|---|---|---|
| `id` | string | The session's id. |
| `name` | string | Its name, or `""`. |
| `created_at` | string | RFC 3339. Omitted for `baseline`. |
| `from` | object | `{"session": <id>}`, the session it was forked from. Omitted for one created empty. |
| `current_source` | object | What named it. `source` is `flag` or `env` for the session the server was pinned to at its start (by `--session` or by `ARCAVE_SESSION`), `pointer` for the current session `session_set` made, `default` for `baseline` when nothing names one. `overrides`, `{"id", "name"}`, is the session the pin hides — the current session, else `baseline` — present only when it is another one. |

### Errors

Only the shared ones above: the current session no longer exists, or its pointer cannot be read.

## `session_set`

Makes a session the current one: every later call given no `session` works in it, and so do the user's own arcave commands in the project directory, which share `.arcave/current_session`.

### Arguments

| Argument | Type | Required | Description |
|---|---|---|---|
| `session` | string | yes | The session to make current, by name or id. |

### Result

```json title="tools/call"
{ "name": "session_set", "arguments": { "session": "agent-work" } }
```

```json title="result"
{
  "id": "019a0c2f-4a6d-7e4b-9a2c-1d5e8b7a4c31",
  "name": "agent-work",
  "created_at": "2026-10-10T12:00:00Z",
  "from": { "session": "00000000-0000-0000-0000-000000000001" }
}
```

| Field | Type | Meaning |
|---|---|---|
| `id` | string | The session's id. |
| `name` | string | Its name, or `""`. |
| `created_at` | string | RFC 3339. Omitted for `baseline`. |
| `from` | object | `{"session": <id>}`, the session it was forked from. Omitted for one created empty. |

### Errors

- **The server is pinned:** `this server is pinned to session "019a0c2f-…" by --session or ARCAVE_SESSION, which outranks the current session: pass session on each call, or restart the server without the pin` — pass `session` on each call.
- **No session has that name or id:** `session not found: "agent-wrok"` — call `session_list`.
- **`session` is `current` or `latest`:** `current and latest name a session to show or copy, never the session a command works in: "latest"` — name it by name or id.

## `session_unset`

Clears the current session, so calls given no `session` work in `baseline` again, and so do the user's own arcave commands. It is also the way out when the current session no longer exists.

### Arguments

None.

### Result

```json title="tools/call"
{ "name": "session_unset", "arguments": {} }
```

```json title="result"
{ "id": "00000000-0000-0000-0000-000000000001", "name": "baseline" }
```

| Field | Type | Meaning |
|---|---|---|
| `id` | string | `baseline`'s id. |
| `name` | string | `baseline`. |
| `created_at` | string | Omitted: `baseline` has none. |
| `from` | object | Omitted: `baseline` was forked from none. |

### Errors

- **The server is pinned:** `this server is pinned to session "019a0c2f-…" by --session or ARCAVE_SESSION, which outranks the current session: pass session on each call, or restart the server without the pin` — pass `session` on each call.

In the CLI: [`arcave session`](../cli/session.md).
