---
title: savepoint_remove
description: "The savepoint_remove MCP tool: removing savepoints by reference or by retention rules, what it returns, and its errors."
keywords: [arcave MCP, savepoint_remove, retention, AI agent, model context protocol]
---

# savepoint_remove

Deletes savepoints of the compose project, in the session the call works in, and the data they hold. **Deletion is permanent.** It reaches no daemon.

The savepoints are selected one of two ways, never both, and one is required:

- **By reference:** `refs`, each an id or a name. Only an id reaches a safety snapshot.
- **By retention rules:** `retain_recent`, `retain_for`, `before_date`, alone or combined. A savepoint survives when **any** rule keeps it. The rules never reach a safety snapshot, a savepoint of another compose project or of another session; `retain_recent: 0` deletes every other savepoint of this compose project in the session.

Pass `dry_run` first to see what a selection reaches. A dry run takes no lock.

## Arguments

| Argument | Type | Required | Description |
|---|---|---|---|
| `compose_project` | string | yes | The compose project, as `docker compose ls` names it. |
| `session` | string | no | The session to work in, by name or id, for this call only. Omit for the session the server works in. |
| `refs` | array of strings | no | Savepoints to delete, each by id or name. Cannot be combined with the retention rules. |
| `retain_recent` | integer | no | Keep this many newest savepoints. `0` keeps none. Omit it, or send `null`, when another selector is meant: `0` is a rule like any other. |
| `retain_for` | string | no | Keep savepoints younger than this duration: `24h`, `7d`, `2w`, `1w2d3h`. |
| `before_date` | string | no | Delete savepoints created before this RFC 3339 timestamp: `2026-06-01T00:00:00Z`. A bare date is refused. |
| `dry_run` | boolean | no | Report what would be deleted, and delete nothing. |

## Result

The call:

```json title="tools/call"
{ "name": "savepoint_remove", "arguments": { "compose_project": "myapp", "retain_recent": 5, "dry_run": true } }
```

returns, as structured content:

```json title="result"
{
  "dry_run": true,
  "removed": [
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
| `dry_run` | boolean | `true` when nothing was deleted. |
| `removed` | array of objects or null | The savepoints deleted, or under `dry_run` the ones that would be, oldest first. Each is the whole record: see [the savepoint record](../output.md#the-savepoint-record). `null` when the selection matched nothing, which is not an error. |

A removal frees the savepoint's own data. What it shares with other savepoints stays until a `gc` finds nothing else uses it.

## Errors

Every refusal below deletes nothing.

- **`refs` and a retention rule together:** `cannot combine savepoint ids or names with retain-recent/retain-for/before-date` — call with one or the other. `retain_recent: 0` counts as a rule.
- **No selector at all:** `specify savepoint ids or names, or at least one of retain-recent, retain-for or before-date` — say what to remove.
- **`retain_recent` is negative:** `retain-recent must be zero or positive` — drop the minus.
- **`retain_for` is negative:** `retain-for must be zero or positive` — drop the minus.
- **`retain_for` is not a duration:** `invalid retain-for duration "a week": …; retain-for takes a duration, e.g. 24h or 7d` — pass a duration.
- **`before_date` is not a timestamp:** `invalid before-date timestamp "2026-06-01": …; before-date takes an RFC 3339 timestamp, e.g. 2026-06-01T00:00:00Z` — pass a full timestamp.
- **A ref matches no savepoint:** `savepoint(s) not found: clean, 019e843e-…` — fix the refs it lists; call `savepoint_list`. A name never reaches a safety snapshot.
- **A name matches several savepoints:** `2 savepoints are named "clean"; name one by id instead: 019e843e-…, 019e8488-…` — pass the id.
- **The default session is not created yet:** `no savepoint has been taken in the default session yet; take one with savepoint_create` — call `savepoint_create` first.
- **`session` names no session:** the text names `session not found` — call `session_list`.
- **Another arcave run holds the project lock:** `another arcave command is already running in this project: a session fork holds the lock for its whole copy, as does a savepoint or rollback for its run; retry when it finishes` — retry when it finishes, or call with `dry_run`, which takes no lock.
- **Another run, possibly on another machine sharing the store, holds the session's lock:** `session … is locked by …: another arcave command, possibly on another machine sharing the store, works in this session; retry when it finishes` — retry when it finishes, or call with `dry_run`, which takes no lock.

A removal deletes each record first and its data second, so one stopped halfway leaves only data no record names, for a `gc`.

In the CLI: [`arcave savepoint remove`](../cli/savepoint_remove.md).
