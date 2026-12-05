---
title: savepoint_list
description: "The savepoint_list MCP tool: its arguments, the savepoint records it returns, and its errors."
keywords: [arcave MCP, savepoint_list, AI agent, model context protocol]
---

# savepoint_list

Lists the committed savepoints of the compose project in the session the call works in. It reads the store alone: it reaches no daemon, stops nothing and takes no lock, so it can be called while another arcave run holds the project.

Safety snapshots, the undo a rollback takes of the live state before it overwrites it, are hidden unless `include_safety_snapshots` is set. List them to find the id that undoes a rollback: `rollback` reaches one by id only.

## Arguments

| Argument | Type | Required | Description |
|---|---|---|---|
| `compose_project` | string | yes | The compose project, as `docker compose ls` names it. |
| `session` | string | no | The session to work in, by name or id, for this call only. Omit for the session the server works in. |
| `include_safety_snapshots` | boolean | no | Also list the safety snapshots. `false` by default. |
| `sort` | string | no | `desc` lists the newest first, the default; `asc` the oldest first. Any other value is refused. |

## Result

The call:

```json title="tools/call"
{ "name": "savepoint_list", "arguments": { "compose_project": "myapp", "include_safety_snapshots": true } }
```

returns, as structured content:

```json title="result"
{
  "savepoints": [
    {
      "id": "019e8491-04c8-7000-8000-000000000000",
      "name": "",
      "description": "",
      "labels": { "arcave-safety-snapshot": "true" },
      "taken_before_rollback_to": { "id": "019e843e-1650-7000-8000-000000000000", "name": "before-migration" },
      "created_at": "2026-06-01T21:22:37.009412Z",
      "provider": "compose",
      "summary": { "units": [ … ], "notices": [ … ] },
      "detail": { … }
    },
    {
      "id": "019e843e-1650-7000-8000-000000000000",
      "name": "before-migration",
      "description": "before the v2 schema",
      "created_at": "2026-06-01T19:41:12.123456789Z",
      "provider": "compose",
      "summary": { "units": [ … ], "notices": [ … ] },
      "detail": { … }
    }
  ]
}
```

| Field | Type | Meaning |
|---|---|---|
| `savepoints` | array of objects | The savepoint records, newest first unless `sort` is `asc`. Each is the whole record, as `savepoint_create` returned it: see [the savepoint record](../output.md#the-savepoint-record). `[]` when there are none, never `null`. |

The CLI prints the bare array; the tool wraps it in `savepoints`, because MCP structured output must be an object.

A safety snapshot has an empty `name` and the label `arcave-safety-snapshot: "true"`. Its `taken_before_rollback_to` names, by id and by the name it had then, the savepoint the rollback it was taken before went to: call `rollback` with the safety snapshot's `id` to undo that rollback.

## Errors

- **`sort` is neither `desc` nor `asc`:** `invalid sort order: "newest", want "desc" or "asc"` — call again with `desc` or `asc`.
- **`session` names no session:** the text names `session not found` — call `session_list`.
- **A savepoint record in the store is corrupt:** `… load savepoint 019e843e-…: parse record: …` — tell the user: the store needs a look.

A record an earlier arcave version or another provider wrote is skipped, not refused. A daemon that is down is no error: the tool does not reach it.

In the CLI: [`arcave savepoint list`](../cli/savepoint_list.md).
