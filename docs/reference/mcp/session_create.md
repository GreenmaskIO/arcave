---
title: session_create
description: "The session_create MCP tool: creates a session, empty or forked from another. Its arguments, result and errors."
keywords: [arcave MCP, session_create, sessions, AI agent, model context protocol]
---

# session_create

Creates a session: empty, or with `from` a copy of another session, every compose project, savepoint and the data they name. The copy keeps each savepoint's id and name. It costs the source's `size_bytes` in time and space, and holds the project lock for its whole copy: every other mutating tool fails with the lock error until it is done.

A fork touches no container, and the new session does not become the current one. To run the forked state, call `session_set` (or pass `session` to each call), then `rollback` to one of its savepoints.

## Arguments

| Argument | Type | Required | Description |
|---|---|---|---|
| `name` | string | no | A name for the session, unique within the arcave project. Not blank, and not `current` or `latest`. |
| `from` | string | no | The session to copy, by name or id; `current` for the session a call given no `session` works in, `latest` for the newest. Omit for an empty session. |

## Result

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

## Errors

- **The name is taken:** `session name is already taken: "agent-work"` — pick another name.
- **The name is another session's id:** `session name is already taken: "019a0c2f-…" is the id of session "agent-work"` — pick another name.
- **The name is blank or reserved:** `invalid session name "current": reserved, it names a session by its role` — pick another name.
- **`from` names no session:** `session not found: "basline"` — call `session_list`.
- **The copy fails or is interrupted:** `fork into sessions/019a0c2f-…: …; the partial session is not committed; its tree is left in the store` — no session was created. `session_list` with `all` shows the directory as `failed`; `session_remove` with its id gives the space back.
- **A call that means the current session, and it no longer exists:** `the current session no longer exists: 019a0c2f-…, named by .arcave/current_session; call session_unset or session_set` — call `session_unset` or `session_set`.
- **A call that means the current session, and its pointer cannot be read:** `the current-session pointer cannot be read…; call session_unset or session_set` — call `session_unset` or `session_set`.
- **Another arcave run holds the project lock:** `another arcave command is already running in this project: a session fork holds the lock for its whole copy, as does a savepoint or rollback for its run; retry when it finishes` — retry when it finishes.

In the CLI: [`arcave session create`](../cli/session_create.md).
