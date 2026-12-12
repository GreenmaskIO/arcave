---
title: session_list
description: "The session_list MCP tool: lists the sessions of the arcave project. Its arguments, result and errors."
keywords: [arcave MCP, session_list, sessions, AI agent, model context protocol]
---

# session_list

Lists the arcave project's sessions, newest first. Read-only, and takes no lock. `baseline` is listed once the first `savepoint_create` has created it.

## Arguments

| Argument | Type | Required | Description |
|---|---|---|---|
| `all` | boolean | no | Also list the session directories without a record: forks still cloning, failed, or left incomplete. |
| `sort` | string | no | `desc` (the default) lists the newest first, `asc` the oldest. |

## Result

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
      "from": { "session": "019a0a8e-3b52-7c1d-8e4f-6a2b9d0c5e17" },
      "status": "ready",
      "current_source": { "source": "pointer" },
      "savepoint_count": 1,
      "safety_snapshot_count": 0,
      "compose_projects": ["myapp"],
      "size_bytes": 734003396
    },
    {
      "id": "019a0a8e-3b52-7c1d-8e4f-6a2b9d0c5e17",
      "name": "baseline",
      "created_at": "2026-10-08T09:30:00Z",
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
| `sessions[].created_at` | string | RFC 3339. Omitted for a directory without a record. |
| `sessions[].from` | object | `{"session": <id>}`, the session it was forked from. Omitted for one created empty. |
| `sessions[].status` | string | `ready` for a session you can work in. Under `all` also `cloning` (a fork is copying it, or died within the last 30 minutes), `failed` (a fork that failed, or went silent for 30 minutes), `incomplete` (an interrupted `session_remove`, or a directory arcave did not write) or `unknown` (its heartbeat could not be read, or reports another operation). |
| `sessions[].current_source` | object | Only on the session a call given no `session` works in: `{"source": …, "overrides": …}` as `session_current` returns it. |
| `sessions[].error` | string | Why a `failed` fork failed, or why an `unknown` directory could not be told. Omitted otherwise. |
| `sessions[].savepoint_count` | number | Its savepoints, safety snapshots not counted. |
| `sessions[].safety_snapshot_count` | number | Its safety snapshots. |
| `sessions[].compose_projects` | array | The compose projects it holds a savepoint of, by name. |
| `sessions[].size_bytes` | number | What its directory occupies in the store, shared image blobs and what removed savepoints left behind included: what `session_remove` frees and what `session_create` with it as `from` costs. |

## Errors

- **`sort` is neither `desc` nor `asc`:** `invalid sort order: "newest", want "desc" or "asc"` — call again with `desc` or `asc`.

In the CLI: [`arcave session list`](../cli/session_list.md).
