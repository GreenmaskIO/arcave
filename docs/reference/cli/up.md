---
title: arcave up
description: Bring the environment up from an arcave savepoint where nothing of it runs — never over a live one, unless --force drops that first with no backup.
keywords: [arcave up, savepoint, docker compose, environment, cold start, force]
---

import Tabs from '@theme/Tabs';
import TabItem from '@theme/TabItem';

# arcave up

Brings the environment up from a savepoint.

```text title="Synopsis"
arcave up [<savepoint-id|name|latest>] [--force]
```

At most one argument; without one it is `latest`, the newest savepoint.

arcave builds the environment from the savepoint and starts it. It builds over **nothing**: while anything of the environment is on the daemon, `up` is refused before anything is written. That is what tells it apart from [`rollback`](rollback.md), which replaces a running environment behind a safety snapshot. `up` takes none — there is nothing to keep.

The usual pair is [`arcave down`](down.md) and `arcave up`: end the environment, bring it back later from a savepoint, the same one or another.

```shell
arcave savepoint create before-break
arcave down
arcave up before-break
```

## Refused over a present environment

What counts as present for a compose project: [An `arcave up` over a present environment](../../providers/compose/rollback_and_deployment.md#an-arcave-up-over-a-present-environment).

**`--force` is destructive.** It drops everything of the environment on the daemon first, with **no backup** — data no savepoint holds included — and then builds the savepoint. To replace a running environment and keep a way back, run `arcave rollback` instead: its safety snapshot undoes it.

## Flags

| Flag | Default | Description |
|---|---|---|
| `--force` | | Drop everything of the environment on the daemon first, with no backup. |

`--force` is what gets an `up` past the named volumes a `docker compose down` left behind, when what they hold is not wanted:

```shell
arcave up before-migration --force
```

The bound it waits on before deciding a start has failed is the provider's: for a compose project, [`compose.wait_timeout`](../../providers/compose/configuration.md#compose). It is a config key with no flag, so one run raises it through its variable.

```shell
ARCAVE_COMPOSE_WAIT_TIMEOUT=5m arcave up latest
```

Raise it whenever a health check is slower than two minutes: a healthy-but-slow start otherwise fails the `up`.

## Selecting the savepoint

| Token | Resolves as |
|---|---|
| None, or `latest` | The savepoint with the newest `created_at`. `latest` is a reserved word. |
| A canonical UUID | An **id**. Exact, and it never falls back to a name. |
| Anything else | A **name**. |

An id is the only form that reaches a hidden [safety snapshot](savepoint_list.md#safety-snapshots-are-hidden). A name matching several savepoints is an error listing the candidates, never a guess.

## How it builds

The compose project is created from the spec the savepoint recorded, the volumes and writable layers are written into it, and it is started; for a compose project, see [A project with no containers](../../providers/compose/rollback_and_deployment.md#a-project-with-no-containers).

If the build fails, arcave removes what it created, and a forced `up` has already dropped what was there. If it fails or is interrupted once volumes are being restored, the interrupted-rollback marker stands, as after a rollback that took no safety snapshot: recover with `arcave rollback` to any savepoint of the session and compose project — see [An interrupted rollback](../interrupted_rollback.md#an-interrupted-rollback).

`up` claims the project lock, the session's lock and the compose project's lock on the daemon, as a rollback does.

## Output

On a terminal, the final tree of the steps on stderr and a summary on stdout; in a script, or with `--format json`, JSON on stdout.

<Tabs groupId="output">
<TabItem value="terminal" label="Terminal" default>

```shell
arcave up before-migration --force
```

```text title="stdout"
Up from before-migration · 019e843e-1650-7000-8000-000000000000 · 2026-06-01 19:41:12
  volumes   1
  layers    2
  dropped   2 containers, 1 volume, 1 network

Warnings (1)
  ! the containers run on the savepoint's writable layers
    → `docker compose up` of your compose file recreates them on its images and drops those layers
```

`dropped` is there only when `--force` dropped something.

</TabItem>
<TabItem value="json" label="JSON">

```shell
arcave up before-migration --force --format json
```

```json title="stdout"
{
  "rolled_back_to": {
    "id": "019e843e-1650-7000-8000-000000000000",
    "name": "before-migration",
    "description": "before the v2 schema",
    "created_at": "2026-06-01T19:41:12.123456789Z",
    "provider": "compose",
    "summary": { "units": [ … ], "notices": [ … ] },
    "detail": { … }
  },
  "restored": {
    "units": [
      { "kind": "volumes", "count": 1, "size_bytes": 0, "stored_bytes": 0 },
      { "kind": "layers", "count": 2, "size_bytes": 0, "stored_bytes": 0 }
    ],
    "notices": [
      {
        "message": "the containers run on the savepoint's writable layers",
        "hint": "`docker compose up` of your compose file recreates them on its images and drops those layers"
      }
    ]
  },
  "detail": { … },
  "discarded": {
    "containers": ["myapp-app-1", "myapp-db-1"],
    "volumes": ["myapp_pgdata"],
    "networks": ["myapp_default"]
  }
}
```

</TabItem>
</Tabs>

| Field | Meaning |
|---|---|
| `rolled_back_to` | The savepoint record that was built, whole: see [the savepoint record](../output.md#the-savepoint-record). |
| `restored` | What was put back. `units` counts it by kind; `size_bytes` and `stored_bytes` are `0`, since a build stores nothing. `notices` are the summary's `Warnings`, the severe first, each a `message`, an optional `hint`, and `severe: true` on the ones that mean data is gone; omitted when there are none. |
| `detail` | The provider's own body, which arcave does not interpret; the compose provider's is in [`up`](../../providers/compose/output.md#up). |
| `discarded` | What `--force` dropped first, as read before the drop, by Docker name: `containers`, `volumes`, `networks`. An anonymous volume goes with its container and is not listed. Omitted when the daemon held nothing of the compose project. |

There is no `safety_snapshot`: `up` takes none.

## Errors

Everything that can refuse does so before anything is written.

- **The daemon holds containers or volumes of the compose project:** `the daemon holds the compose project already: containers myapp-app-1, myapp-db-1; volumes myapp_pgdata; pass --force to drop all of it first, with no backup; 'arcave rollback' replaces a running environment and keeps a safety snapshot`
- **No savepoint to bring up:** `finding savepoint "latest": no savepoints exist; start the compose project with 'docker compose up -d', then take one with 'arcave savepoint create'`
- **The default session is not created yet:** `no savepoint has been taken in the default session yet; take one with 'arcave savepoint create'`
- **The id or name is not there:** `finding savepoint "clean": savepoint not found: clean`
- **The name matches several:** `finding savepoint "clean": 2 savepoints are named "clean"; name one by id instead: 019e843e-…, 019e8488-…`
- **An interrupted rollback is marked:** `require no inflight: rollback to savepoint 019e843e-… was interrupted (restoring): …; recover with ` followed by the `arcave rollback` command to run. `--force` does not get past it.
- **Another arcave run holds the lock:** `another arcave command is already running in this project`
- **Another arcave command works on the compose project through the same daemon for over 60 seconds:** `compose project <name> is locked on the daemon by <operation> on <host> (pid <pid>), …`
- **Something outside the compose project holds a volume `--force` drops:** `the daemon still holds the compose project after its drop: volumes myapp_pgdata: …; stop or remove what holds them, then run it again`
- **The build or the start fails:** `up failed: …`. arcave removed what it created; if it could not, the error ends `; what it created could not be removed: …`. Past the start of the restore the marker stands: see [How it builds](#how-it-builds).

The compose provider's errors: [`arcave up`](../../providers/compose/troubleshooting.md#arcave-up).

## Next step

[`arcave down`](down.md) — end the environment arcave brought up.
