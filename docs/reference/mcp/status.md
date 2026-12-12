---
title: status
description: "The status MCP tool: its arguments, the status object it returns, and its errors."
keywords: [arcave MCP, status, AI agent, model context protocol]
---

# status

Reports what runs for a compose project: which savepoint a rollback deployed, from which session and when, the state of what runs, and a rollback in progress or interrupted. Read-only: it takes no lock, stops nothing and writes nothing, so it can be called before tests, after a rollback, or beside a running rollback.

What is deployed is read off the Docker daemon, so the answer holds even after the savepoint or its session is removed. The store only adds to it: whether the deployed savepoint still exists, and its description.

## Arguments

| Argument | Type | Required | Description |
|---|---|---|---|
| `compose_project` | string | yes | The compose project, as `docker compose ls` names it. |
| `session` | string | no | The session the user works in, by name or id. Omit for the session the server works in. It decides the result's `session` and the `other-session` notice. |

## Result

The call:

```json title="tools/call"
{ "name": "status", "arguments": { "compose_project": "myapp" } }
```

returns, as structured content:

```json title="result"
{
  "compose_project": "myapp",
  "checked_at": "2026-11-07T17:14:00Z",
  "state": "degraded",
  "session": { "id": "019e83f0-2b10-7000-8000-000000000000", "name": "baseline" },
  "deployment": {
    "deployed_at": "2026-11-07T14:02:11Z",
    "arcave_project": "myapp",
    "session": { "id": "019e83f0-2b10-7000-8000-000000000000", "name": "baseline" },
    "savepoint": {
      "id": "019e843e-1650-7000-8000-000000000000",
      "name": "before-migration",
      "created_at": "2026-11-06T19:41:00Z",
      "safety_snapshot": false,
      "description": "the schema before 0042"
    },
    "record": "found"
  },
  "rollback_in_flight": null,
  "head": null,
  "unreadable": [],
  "notices": [
    { "code": "replica-recreated", "message": "web-2 was recreated outside arcave 34m ago …" }
  ],
  "detail": { … }
}
```

| Field | Type | Meaning |
|---|---|---|
| `compose_project` | string | The compose project asked about. |
| `checked_at` | string | When the daemon was read, RFC 3339; every age is counted from it. |
| `state` | string | One word for the environment: `rollback-pending` while an inflight marker names the compose project, else the provider's word. The compose provider's (`running`, `starting`, `degraded`, `stopped`, `absent`) are in [States](../../providers/compose/output.md#states). An unhealthy project is no error. |
| `session` | object or null | The session the user works in, `{id, name}` — only `name` while `baseline` is not created yet; `null` when it could not be resolved. |
| `deployment` | object or null | What arcave deployed; `null` when nothing it deployed runs. |
| `deployment.deployed_at`, `deployment.arcave_project`, `deployment.session` | | When it was deployed, the arcave project whose store holds the savepoint, and the session it was rolled back from. Read off the daemon. |
| `deployment.savepoint` | object | `id`, `created_at`, `safety_snapshot`, and `name` unless it has none (a safety snapshot never has), read off the daemon; `description`, from the record, only when `record` is `found`. |
| `deployment.record` | string | Whether the deployed savepoint's session still holds it: `found`, `missing` (the savepoint or its session removed since) or `unreadable`. Absent when `arcave_project` is another arcave project's, whose store is not read. |
| `rollback_in_flight` | object or null | The inflight marker: `phase`, `session`, `target`, `safety` (omitted when the rollback took none), `at`, and `recover`, the savepoint a rollback to recovers. A running rollback and an interrupted one look the same. `null` when none stands. |
| `head` | object or null | The savepoint the environment stands at, as the head marker of this arcave project names it: `session`, `savepoint` (each `{id, name}`), `operation` (`create`, `rollback`, `up` or `revert`) and `at`. The next savepoint records it as its `parent`. `deployment` says what the containers were built from, which a savepoint taken since does not change. `null` when no marker stands, another arcave project wrote it, or it names a session this arcave project's store does not hold. |
| `unreadable` | array | What could not be read, each `{source, error}`, `source` being `store`, `session`, `inflight-marker` or `head-marker`. The daemon's part of the result is whole either way. |
| `notices` | array | What is wrong, the severe first, each `{code, message, severe}`. Act on `code`, which is stable; the wording of `message` may change. A status notice carries no `hint`. The codes are below. |
| `detail` | object | The provider's own body; the compose provider's (`source`, `replaced`, `services` with replicas, states, health and ports) is in [`status`](../../providers/compose/output.md#status). |

arcave's notice codes; the compose provider's are in [Warning codes](../../providers/compose/output.md#warning-codes):

| `code` | What it means | What to do |
|---|---|---|
| `rollback-pending` | A rollback is running, or was interrupted. | Once nothing else runs, call `rollback` with `ref` set to `rollback_in_flight.recover`. A rollback started while the other still works is refused, so trying is safe. |
| `store-unreadable` | The store could not be read; the result shows the daemon alone. | Ask the user to check `storage` and `encryption.key`. |
| `session-unresolved` | The current session names a session removed since, or the sessions could not be listed. | For a removed session, call `session_unset` or `session_set`. |
| `inflight-marker-unreadable` | The inflight marker could not be read, so a rollback in progress may go unseen. | Call again; if it persists, check the daemon. |
| `head-session-gone` | The head marker names a session this arcave project's store does not hold: the store was removed and made anew, or the session was removed. `head` is `null`; the next savepoint records no parent. | Nothing: the next `savepoint_create`, `rollback` or `up` replaces the marker. |
| `deployed-savepoint-gone` | The deployed savepoint, or its session, was removed since: no rollback can return to it. | Call `savepoint_create` to keep what runs now. |
| `other-arcave-project` | Another checkout of this compose project, under another `project.name`, deployed it. Its savepoint is not looked up. | Ask from that checkout. |
| `other-session` | The deployed savepoint is another session's than the one the user works in. | Call `session_set` to work in it. |
| `safety-snapshot-deployed` | A rollback's undo runs: something rolled back to it, or a failed rollback put it back. | Call `savepoint_create` to keep what runs now. |

## Errors

A store, a current session or an inflight marker that cannot be read is no tool error: `unreadable` says what, and the rest is returned. The tool fails only when it can say nothing.

- **`compose_project` is missing:** the call's argument validation error, naming `compose_project` — pass it.
- **`compose_project` is not a valid name:** the text names the invalid compose project name — pass the name `docker compose ls` shows.
- **`session` names no session:** the text names `session not found` — call `session_list`.
- **The Docker daemon cannot be read:** the daemon client's error — ask the user to start Docker or check `docker.host`.

In the CLI: [`arcave status`](../cli/status.md).
