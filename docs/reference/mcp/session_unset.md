---
title: session_unset
description: "The session_unset MCP tool: clears the current session. Its arguments, result and errors."
keywords: [arcave MCP, session_unset, sessions, AI agent, model context protocol]
---

# session_unset

Clears the current session, so calls given no `session` work in `baseline` again, and so do the user's own arcave commands. It is also the way out when the current session no longer exists. Before the first `savepoint_create` creates `baseline`, the result carries only its `name`.

## Arguments

None.

## Result

```json title="tools/call"
{ "name": "session_unset", "arguments": {} }
```

```json title="result"
{ "id": "019a0a8e-3b52-7c1d-8e4f-6a2b9d0c5e17", "name": "baseline", "created_at": "2026-10-08T09:30:00Z" }
```

| Field | Type | Meaning |
|---|---|---|
| `id` | string | `baseline`'s id. Omitted while `baseline` is not created yet. |
| `name` | string | `baseline`. |
| `created_at` | string | RFC 3339. Omitted while `baseline` is not created yet. |
| `from` | object | Omitted: `baseline` was forked from none. |

## Errors

- **The server is pinned:** `this server is pinned to session "019a0c2f-…" by --session or ARCAVE_SESSION, which outranks the current session: pass session on each call, or restart the server without the pin` — pass `session` on each call.
- **Another arcave run holds the project lock:** `another arcave command is already running in this project: a session fork holds the lock for its whole copy, as does a savepoint or rollback for its run; retry when it finishes` — retry when it finishes.

In the CLI: [`arcave session unset`](../cli/session_unset.md).
