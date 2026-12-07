---
title: session_set
description: "The session_set MCP tool: makes a session the current one. Its arguments, result and errors."
keywords: [arcave MCP, session_set, sessions, AI agent, model context protocol]
---

# session_set

Makes a session the current one: every later call given no `session` works in it, and so do the user's own arcave commands in the project directory, which share `.arcave/current_session`.

## Arguments

| Argument | Type | Required | Description |
|---|---|---|---|
| `session` | string | yes | The session to make current, by name or id. |

## Result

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

## Errors

- **The server is pinned:** `this server is pinned to session "019a0c2f-…" by --session or ARCAVE_SESSION, which outranks the current session: pass session on each call, or restart the server without the pin` — pass `session` on each call.
- **No session has that name or id:** `session not found: "agent-wrok"` — call `session_list`.
- **`session` is `current` or `latest`:** `current and latest name a session to show or copy, never the session a command works in: "latest"` — name it by name or id.
- **Another arcave run holds the project lock:** `another arcave command is already running in this project: a session fork holds the lock for its whole copy, as does a savepoint or rollback for its run; retry when it finishes` — retry when it finishes.

In the CLI: [`arcave session set`](../cli/session_set.md).
