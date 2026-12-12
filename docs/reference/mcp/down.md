---
title: down
description: "The down MCP tool: ending the environment arcave deployed, its arguments, result and errors."
keywords: [arcave MCP, down, AI agent, model context protocol]
---

# down

Ends the environment on the Docker daemon: removes the compose project's containers, its networks, the volumes it owns, its containers' anonymous volumes and its restored layer tags (`arcave/…:sp-<savepoint-id>`). External volumes and bind mounts stay.

**Destructive.** It takes no savepoint: whatever changed since the last one is lost, and so is every volume a savepoint leaves out. Call `savepoint_create` first to keep it.

The call goes ahead only when every replica's deployment labels name this session of this arcave project; [`status`](status.md) shows who deployed the environment. A compose project the daemon holds nothing of is not refused: the result names nothing. Before the first `savepoint_create` creates `baseline`, a call naming no `session` is refused, `force` or not. The call takes the project lock and no session lock, and needs a reachable daemon. The tool is marked destructive.

## Arguments

| Argument | Type | Required | Description |
|---|---|---|---|
| `compose_project` | string | yes | The compose project to take down, as `docker compose ls` names it. |
| `session` | string | no | The session to work in, by name or id, for this call only. Omit for the session the server works in. The environment must have been deployed from it. |
| `force` | boolean | no | Take the environment down whoever deployed it, `docker compose up` included, and clear this compose project's interrupted-rollback marker. The cleared rollback's safety snapshot is then the last copy of the state before that rollback. |

## Result

The call:

```json title="tools/call"
{ "name": "down", "arguments": { "compose_project": "myapp" } }
```

returns, as structured content:

```json title="result"
{
  "compose_project": "myapp",
  "session": { "id": "019a0c2f-4a6d-7e4b-9a2c-1d5e8b7a4c31", "name": "feat/add-new-table" },
  "deployment": {
    "deployed_at": "2026-06-02T09:12:40Z",
    "arcave_project": "myapp",
    "session": { "id": "019a0c2f-4a6d-7e4b-9a2c-1d5e8b7a4c31", "name": "feat/add-new-table" },
    "savepoint": { "id": "019e843e-1650-7000-8000-000000000000", "name": "before-migration",
                   "created_at": "2026-06-01T19:41:12.123456789Z", "safety_snapshot": false }
  },
  "forced": false,
  "discarded": {
    "containers": ["myapp-app-1", "myapp-db-1"],
    "volumes": ["myapp_pgdata"],
    "networks": ["myapp_default"]
  },
  "removed_tags": [
    "arcave/myapp-app-1-myapp-latest:sp-019e843e-1650-7000-8000-000000000000",
    "arcave/myapp-db-1-postgres-16:sp-019e843e-1650-7000-8000-000000000000"
  ]
}
```

| Field | Type | Meaning |
|---|---|---|
| `compose_project` | string | The compose project taken down. |
| `session` | object | The session the call ran in: `id` and `name`. |
| `deployment` | object | What the replicas' deployment labels named: `deployed_at`, `arcave_project`, `session`, and `savepoint` (`id`, `name`, `created_at`, and `safety_snapshot`, `true` when a safety snapshot was deployed). Omitted when none did. |
| `forced` | boolean | `true` when `force` skipped the check of who deployed it. |
| `cleared_inflight` | object | The interrupted-rollback marker a forced call cleared: `phase`, `session`, `compose_project`, `target` (the savepoint being restored), `safety` (its safety snapshot, empty when it took none), `at`. Omitted when it cleared none. |
| `discarded` | object | What the daemon held of the compose project, as read before the drop, by Docker name: `containers`, `volumes`, `networks`, each `[]` when there was nothing. An anonymous volume goes with its container and is not listed. |
| `removed_tags` | array of strings | The `arcave/…:sp-<savepoint-id>` tags of the compose project's restored layers that came off, whichever session restored them; `[]` when there were none. |
| `notices` | array | What the call left behind and why, each a `message`, a `hint` when there is something to do, and `severe: true` on the ones that put data at risk: a network another container still uses, a tag the daemon would not remove, the safety snapshot of a cleared marker, a [head marker](../../providers/compose/internals.md#the-head-marker) that would not clear (`code` `head-marker-not-cleared`). Omitted when there are none. |

When `force` cleared a marker whose rollback took a safety snapshot, a severe notice names it: `the inflight marker of an interrupted rollback was cleared; its safety snapshot 019e8491-… is the last copy of the state before that rollback, and a gc may now retire it`. Tell the user: `rollback` to that id before a `gc` retires it is the only way back.

## Errors

A refused or failed call is a tool error whose text reads as below. Every refusal comes before anything is removed.

- **Another session deployed the environment:** `the environment was deployed from elsewhere: session "feat/add-new-table" (019a0c2f-…); call it with session feat/add-new-table, or pass force to take it down anyway` — call again with that `session`.
- **Another arcave project deployed it:** `the environment was deployed from elsewhere: session "…" (…) of arcave project "other"; …, or pass force to take it down anyway` — ask the user before passing `force`.
- **No rollback built it (`docker compose up`):** `the environment was not deployed by arcave: no deployment labels on app-1, db-1; pass force to take it down anyway` — ask the user before passing `force`.
- **An interrupted rollback's marker stands for this compose project:** `rollback to savepoint 019e843e-… was interrupted (restoring): …; recover by calling rollback with session …, compose_project myapp and ref 019e8491-…` — make the call the text names, or, if the environment is not wanted, call again with `force`, which clears the marker.
- **An interrupted rollback's marker stands for another compose project:** the same text, naming the other compose project — recover that compose project first; `force` does not help.
- **Something outside the compose project holds one of its volumes:** `the daemon still holds the compose project after its drop: volumes myapp_pgdata: …; stop or remove what holds them, then call it again` — ask the user to stop or remove the holder, then call again. The marker and the tags stay.
- **The environment went, but the marker could not be cleared:** `the environment is down; clearing the inflight marker: …` — call again with `force`.
- **`session` names no session:** the text names `session not found` — call `session_list`.
- **No savepoint was taken in the default session yet:** `no savepoint has been taken in the default session yet; take one with savepoint_create` — call `savepoint_create`, or ask the user to take the environment down with `docker compose down`.
- **Another arcave run holds the project lock:** `another arcave command is already running in this project: a session fork holds the lock for its whole copy, as does a savepoint or rollback for its run; retry when it finishes` — retry when it finishes.

The compose provider's own errors: [`arcave down`](../../providers/compose/troubleshooting.md#arcave-down).

In the CLI: [`arcave down`](../cli/down.md).
