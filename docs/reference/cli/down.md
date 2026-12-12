---
title: arcave down
description: End the environment arcave deployed, once its deployment proves it is this session's.
keywords: [arcave down, docker compose down, environment, teardown, restored layers, force]
---

import Tabs from '@theme/Tabs';
import TabItem from '@theme/TabItem';

# arcave down

Ends the environment on the daemon.

```text title="Synopsis"
arcave down [--force]
```

No arguments.

arcave takes the environment off the daemon. What that takes for a compose project: [What an `arcave down` takes](../../providers/compose/rollback_and_deployment.md#what-an-arcave-down-takes).

**A down is destructive.** It takes no savepoint: whatever changed since the last one is lost, and so is every volume a savepoint leaves out. Take one first:

```shell
arcave savepoint create before-down
arcave down
```

## Whose environment it takes

`down` takes only an environment this session deployed. Otherwise it is refused:

| Deployed by | Error |
|---|---|
| Another session, or another arcave project — a checkout with another `project.name` | `the environment was deployed from elsewhere` |
| Not arcave — `docker compose up` | `the environment was not deployed by arcave` |

A checkout with the same `project.name` is the same arcave project: from it, in the same session, `down` takes the environment. Before the first `savepoint create` creates `baseline`, `down` naming no session is refused, `--force` or not: take the environment down with `docker compose down`, or take a savepoint first.

The error names the session to run it in — `arcave --session feat/add-new-table down` — or pass `--force`. [`arcave status`](status.md) shows who deployed it. `--force` is also how to take down what `docker compose up` built.

## `--force`

`--force`:

* takes the environment down, whoever deployed it;
* clears an interrupted-rollback marker of **this** compose project.

The cleared rollback's safety snapshot is the last copy of the state before it; `cleared_inflight` in the result names it. Roll back to it before [`arcave gc`](gc.md) retires it.

A marker of another compose project refuses the down, forced or not.

## Locks

`down` takes the project lock, `.arcave/lock`, then the compose project's lock on the daemon, and no session lock. The daemon lock keeps it out of a rollback, up or gc of the same compose project from another checkout or session; it waits up to 60 seconds for one, and `--force` does not break it. It needs a reachable daemon.

## Flags

| Flag | Default | Description |
|---|---|---|
| `--force` | | Take the environment down whoever deployed it, and clear this compose project's inflight marker. |

## Output

<Tabs groupId="output">
<TabItem value="terminal" label="Terminal" default>

```shell
arcave down
```

```text title="stdout"
Took down myapp
  deployed  before-migration (019e843e-1650-7000-8000-000000000000) · session feat/add-new-table
  dropped   2 containers, 1 volume, 1 network
  layers    2 tags removed
```

Forced, over a compose project that held nothing:

```shell
arcave down --force
```

```text title="stdout"
Nothing of myapp to take down
  dropped   nothing

Warnings (1)
  ! forced: whose environment it was was not checked
```

</TabItem>
<TabItem value="json" label="JSON">

```shell
arcave down --format json
```

```json title="stdout"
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

</TabItem>
</Tabs>

| Field | Meaning |
|---|---|
| `compose_project` | The compose project taken down. |
| `session` | The session the down ran in: `id` and `name`. |
| `deployment` | What the replicas' deployment labels named: `deployed_at`, `arcave_project`, `session`, and `savepoint` (`id`, `name`, `created_at`, and `safety_snapshot`, `true` when a safety snapshot was deployed). Omitted when none did. |
| `forced` | `true` when `--force` skipped the check of who deployed it. |
| `cleared_inflight` | The interrupted-rollback marker a forced down cleared: `phase`, `session`, `compose_project`, `target` (the savepoint being restored), `safety` (its safety snapshot, empty when it took none), `at`. Omitted when it cleared none. |
| `discarded` | What the daemon held of the compose project, as read before the drop, by Docker name: `containers`, `volumes`, `networks`, each `[]` when there was nothing. An anonymous volume goes with its container and is not listed. |
| `removed_tags` | The `arcave/…:sp-<savepoint-id>` tags of the compose project's restored layers that came off, whichever session restored them; `[]` when there were none. |
| `notices` | What `down` left behind and why, each a `message`, an optional `hint`, and `severe: true` on the ones that put data at risk: a network something else still uses, a tag that would not come off, the safety snapshot of a cleared marker, a [head marker](../../providers/compose/internals.md#the-head-marker) that would not clear (`code` `head-marker-not-cleared`). Omitted when there are none. |

## Errors

Every refusal comes before anything is removed.

- **Another session deployed the environment:** `the environment was deployed from elsewhere: session "feat/add-new-table" (019a0c2f-…); run it in that session with --session feat/add-new-table, or pass --force to take it down anyway`
- **Another arcave project deployed it:** `the environment was deployed from elsewhere: session "…" (…) of arcave project "other"; …`
- **No rollback built it (`docker compose up`):** `the environment was not deployed by arcave: no deployment labels on app-1, db-1; pass --force to take it down anyway`
- **An interrupted rollback of this compose project is marked:** `rollback to savepoint 019e843e-… was interrupted (restoring): …; recover with ` followed by the `arcave rollback` command to run. Or `--force` the compose project down, which clears the marker.
- **An interrupted rollback of another compose project is marked:** the same error, naming that compose project. `--force` does not get past it.
- **Something outside the compose project holds one of its volumes:** `the daemon still holds the compose project after its drop: volumes myapp_pgdata: …; stop or remove what holds them, then run it again`. The marker and the tags stay.
- **The environment went, but the marker could not be cleared:** `the environment is down; clearing the inflight marker: …`. Run `arcave down --force` again.
- **Another arcave run holds the lock:** `another arcave command is already running in this project`
- **`no savepoint has been taken in the default session yet`:** `baseline` is not created yet; `arcave savepoint create` creates it, or `docker compose down` takes the environment down without arcave.
- **Another arcave command works on the compose project through the same daemon for over 60 seconds:** `compose project <name> is locked on the daemon by <operation> on <host> (pid <pid>), …`

The compose provider's errors: [`arcave down`](../../providers/compose/troubleshooting.md#arcave-down).

## Next step

[`arcave up`](up.md) — bring it back from a savepoint.
