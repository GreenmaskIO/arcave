---
title: session_current
description: "The session_current MCP tool: shows the session a call works in. Its arguments, result and errors."
keywords: [arcave MCP, session_current, sessions, AI agent, model context protocol]
---

# session_current

The session a call given no `session` works in, and what named it. Read-only.

## Arguments

None.

## Result

```json title="tools/call"
{ "name": "session_current", "arguments": {} }
```

```json title="result"
{
  "id": "019a0c2f-4a6d-7e4b-9a2c-1d5e8b7a4c31",
  "name": "agent-work",
  "created_at": "2026-10-10T12:00:00Z",
  "from": { "session": "019a0a8e-3b52-7c1d-8e4f-6a2b9d0c5e17" },
  "current_source": { "source": "flag", "overrides": { "id": "019a0a8e-3b52-7c1d-8e4f-6a2b9d0c5e17", "name": "baseline" } }
}
```

| Field | Type | Meaning |
|---|---|---|
| `id` | string | The session's id. Omitted while `baseline` is not created yet. |
| `name` | string | Its name, or `""`. |
| `created_at` | string | RFC 3339. Omitted while `baseline` is not created yet. |
| `from` | object | `{"session": <id>}`, the session it was forked from. Omitted for one created empty. |
| `current_source` | object | What named it. `source` is `flag` or `env` for the session the server was pinned to at its start (by `--session` or by `ARCAVE_SESSION`), `pointer` for the current session `session_set` made, `default` for `baseline` when nothing names one. `overrides`, `{"id", "name"}`, is the session the pin hides — the current session, else `baseline` — present only when it is another one. |

## Errors

- **A call that means the current session, and it no longer exists:** `the current session no longer exists: 019a0c2f-…, named by .arcave/current_session; call session_unset or session_set` — call `session_unset` or `session_set`.
- **A call that means the current session, and its pointer cannot be read:** `the current-session pointer cannot be read…; call session_unset or session_set` — call `session_unset` or `session_set`.

In the CLI: [`arcave session current`](../cli/session_current.md).
