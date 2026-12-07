---
title: session_show
description: "The session_show MCP tool: shows one session and what it holds. Its arguments, result and errors."
keywords: [arcave MCP, session_show, sessions, AI agent, model context protocol]
---

# session_show

One session and its committed savepoints, grouped by compose project: compose projects by name, each one's savepoints newest first, safety snapshots among them. Read-only, takes no lock, and reads the store alone.

## Arguments

| Argument | Type | Required | Description |
|---|---|---|---|
| `session` | string | no | The session to show, by name or id, `latest` for the newest. Omit, or pass `current`, for the session a call given no `session` works in. |

## Result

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

## Errors

- **No session has that name or id:** `session not found: "agent-wrok"` — call `session_list`.
- **Several sessions have that name:** `2 sessions are named "agent-work"; name the session by id instead: 019a0c2f-…, 019a0c31-…` — call again with one of the ids.
- **A call that means the current session, and it no longer exists:** `the current session no longer exists: 019a0c2f-…, named by .arcave/current_session; call session_unset or session_set` — call `session_unset` or `session_set`.
- **A call that means the current session, and its pointer cannot be read:** `the current-session pointer cannot be read…; call session_unset or session_set` — call `session_unset` or `session_set`.

In the CLI: [`arcave session show`](../cli/session_show.md).
