---
title: session_remove
description: "The session_remove MCP tool: removes a session and everything it holds. Its arguments, result and errors."
keywords: [arcave MCP, session_remove, sessions, AI agent, model context protocol]
---

# session_remove

Deletes a session and every savepoint it holds, permanently. A compose project running from it is left as it is: only the savepoints go.

`baseline` is refused without `force`; with it, it is deleted whole, like any session, and the next `savepoint_create` makes it anew. The current session, and the one the server is pinned to, are refused without `force`; with it, a removed current session clears `.arcave/current_session`, so calls given no `session` work in `baseline` again. A directory without a record (`failed`, `incomplete`, `cloning` or `unknown` in `session_list` with `all`) is removed by its id.

## Arguments

| Argument | Type | Required | Description |
|---|---|---|---|
| `session` | string | yes | The session to remove, by name or id; a directory without a record by id only. |
| `force` | boolean | no | Also remove `baseline`, the current or the pinned session, or a directory still `cloning` or `unknown`. |

## Result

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

## Errors

- **No session has that name or id:** `session not found: "agent-wrok"` — call `session_list`, with `all` for directories without a record.
- **`session` is empty:** `no session named` — name one.
- **`session` is `current` or `latest`:** `current and latest name a session to show or copy, never the session a command works in: "current"` — name it by name or id.
- **`baseline`, without `force`:** `the default session cannot be deleted; pass force to delete it, every savepoint it holds included; the next savepoint_create makes it anew` — pass `force` only to delete it.
- **The current session, without `force`:** `session is the current session: 019a0c2f-…; switch with session_set or session_unset first, or pass force to delete it anyway` — switch away first, or pass `force`. On a pinned server the fix reads `pass force to delete it anyway`.
- **The pinned session, without `force`:** `session is the current session: 019a0c2f-… is the session this MCP server is pinned to; …` — pass `force`.
- **A directory still `cloning`, without `force`:** `session is still being cloned: 019a0c2f-…'s heartbeat is younger than its stale age; if no fork is running, pass force to delete it` — pass `force` only if no fork is running.
- **A directory `unknown`, without `force`:** `session tree status is unknown: 019a0c2f-…: …; if nothing is writing it, pass force to delete it` — pass `force` only if nothing writes it.
- **The removal stops partway:** `deleting session 019a0c2f-…: …; the session is partly removed; call session_remove again with the session id to remove the rest` — call again with the id.
- **Another command works in that session:** `… session is locked: another arcave command, possibly on another machine sharing the store, works in this session; retry when it finishes` — retry when it finishes.
- **Another arcave run holds the project lock:** `another arcave command is already running in this project: a session fork holds the lock for its whole copy, as does a savepoint or rollback for its run; retry when it finishes` — retry when it finishes.

In the CLI: [`arcave session remove`](../cli/session_remove.md).
