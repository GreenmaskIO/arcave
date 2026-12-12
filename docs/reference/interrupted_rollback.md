---
title: Interrupted rollback
description: Recovering from an interrupted rollback — finding and applying its safety snapshot, what each phase means, a rollback that took no safety snapshot, and what to do when the way back is gone.
keywords: [arcave recovery, interrupted rollback, safety snapshot, inflight marker, docker compose]
---

import Tabs from '@theme/Tabs';
import TabItem from '@theme/TabItem';

# Interrupted rollback

## An interrupted rollback

**Symptom.** Every command that changes the compose project — `rollback`, `savepoint create`, `up`, `down` — refuses to run (`rollback` prefixes it with `require no inflight: `):

Error: `rollback to savepoint … was interrupted`. It ends with the `arcave rollback` command that recovers.

**What happened.** A rollback was killed after it began writing. The [inflight marker](../internals/guarantees.md#the-interrupted-rollback-marker) records the phase it died in, and refuses the next workflow that changes the compose project so nothing is built on a half-written environment. Where the compose provider keeps it: [The interrupted-rollback marker on the daemon](../providers/compose/rollback_and_deployment.md#the-interrupted-rollback-marker-on-the-daemon).

**The remedy.** Return to the safety snapshot that rollback took of the pre-rollback state. It is the one operation the marker lets through, and only in the session and compose project the marker names. The error ends with the full command, `--session` and `-p` included, as above; over MCP it names the `rollback` tool's `session`, `compose_project` and `ref` instead.

`arcave status` reports the marker while it stands (`rollback-pending`), its `rollback_in_flight.recover` naming the savepoint to roll back to. Pass the same two flags to the commands below.

```shell
arcave status
```

<Tabs groupId="output">
<TabItem value="terminal" label="Terminal" default>

```text title="stdout"
myapp · rollback in progress or interrupted · target 019e843e-1650-7000-8000-000000000000
  phase      restoring, since 2026-06-01 21:22 (0s ago)
  safety     019e8491-04c8-7000-8000-000000000000
  session    default

SERVICE  REPLICAS  STATE    UP  PORTS
db       0/1       created  —

Warnings (3)
  ! a rollback to 019e843e-1650-7000-8000-000000000000 is in progress or was interrupted while restoring the volumes [rollback-pending]
  ! db-1 was created but never started [replica-created]
  ! no container runs [compose-project-stopped]
```

</TabItem>
<TabItem value="json" label="JSON">

```json title="stdout (trimmed)"
{
  "compose_project": "myapp",
  "state": "rollback-pending",
  "session": { "id": "019e83f0-2b10-7000-8000-000000000000", "name": "default" },
  "rollback_in_flight": {
    "phase": "restoring",
    "session": "019e83f0-2b10-7000-8000-000000000000",
    "target": "019e843e-1650-7000-8000-000000000000",
    "safety": "019e8491-04c8-7000-8000-000000000000",
    "at": "2026-06-01T21:22:41.559617Z",
    "recover": "019e8491-04c8-7000-8000-000000000000"
  },
  …
}
```

</TabItem>
</Tabs>

```shell title="1. Find it"
arcave savepoint list --include-safety-snapshots
```

<Tabs groupId="output">
<TabItem value="terminal" label="Terminal" default>

```text title="stdout"
NAME                                          ID                                    CREATED           VOLUMES  LAYERS  STORED   NOT COVERED
before rollback to before-migration (safety)  019e8491-04c8-7000-8000-000000000000  2026-06-01 21:22  1        2       3.9 MB   1
before-migration                              019e843e-1650-7000-8000-000000000000  2026-06-01 19:41  1        2       173 MB   1
```

</TabItem>
<TabItem value="json" label="JSON">

```json title="stdout (each record trimmed)"
[
  {
    "id": "019e8491-04c8-7000-8000-000000000000",
    "name": "",
    "description": "",
    "labels": { "arcave-safety-snapshot": "true" },
    "taken_before_rollback_to": { "id": "019e843e-1650-7000-8000-000000000000", "name": "before-migration" },
    "created_at": "2026-06-01T21:22:37.009412Z",
    …
  },
  {
    "id": "019e843e-1650-7000-8000-000000000000",
    "name": "before-migration",
    "description": "before the v2 schema",
    "created_at": "2026-06-01T19:41:12.123456789Z",
    …
  }
]
```

</TabItem>
</Tabs>

A safety snapshot has no name: its `taken_before_rollback_to` names the savepoint that rollback was applying, by id and by the name it had then, so it always says which rollback it was taken before.

```shell title="2. Apply it, by id"
arcave rollback 019e8491-04c8-7000-8000-000000000000
```

```text title="stderr + stdout"
✔ rollback 019e8491-04c8-7000-8000-000000000000  7.6s
├── ✔ project.introspect                         0.1s
├── ✔ rollback.prepare                           1.2s
├── ✔ rollback.apply                             5.3s
└── ✔ rollback.cleanup                           0.0s

Rolled back to the state before rollback to before-migration · 019e8491-04c8-7000-8000-000000000000 · 2026-06-01 21:22:37
  volumes   1
  layers    1
  safety    none

Warnings (1)
  ! the containers run on the savepoint's writable layers
    → `docker compose up` of your compose file recreates them on its images and drops those layers
```

The marker is cleared with it: `arcave status` reports `running` again, and the commands that were refused run.

An id is the only reference that reaches a safety snapshot: `latest` and name lookups skip them.

```shell title="3. Once the environment is right, remove it"
arcave savepoint remove 019e8491-04c8-7000-8000-000000000000
```

Not before. Until then it is the last copy of the pre-rollback state. `gc` refuses to delete in the marker's session, unless the daemon cannot be reached; `savepoint remove` and `session remove` do not read the marker, so nothing but you keeps it from them; see [The way back from an interrupted rollback is gone](#the-way-back-from-an-interrupted-rollback-is-gone).

**What the phase tells you.** The remedy above is the same in every case; the phase says how much was overwritten.

| Phase | What it means |
|---|---|
| `recreating` | Died between the teardown and the containers existing again. The volumes are untouched. |
| `restoring` | Died while writing volumes. The environment is partly overwritten. |
| `restore-done` | Every volume was written back; only the start did not finish. A failed rollback of a project with no containers has removed what it created, so it reads `restoring` instead. |
| `inconsistent` | The automatic replay failed too. The safety snapshot is retained and is the last copy of the pre-rollback state. |

**A killed rollback leaves no container of arcave's own.** The containers arcave runs to move volume data stop and are removed by the daemon once the arcave that ran them is gone, so neither `arcave down` nor `docker compose down -v` is held up by them. One killed between its creation and its start never runs: the next arcave command that changes the compose project removes it. The volume one of them was writing is left partly written: the remedy is the same as above.

**A rollback that took no safety snapshot** — of an environment with nothing running, or one run with `--no-safety-snapshot` — has nothing to return to. The error says so, and names the savepoint the rollback was applying:

Error: `a rollback that took no safety snapshot was interrupted`

A rollback of this kind that fails, rather than is interrupted, leaves the same marker: its own error is `rollback failed: …`, and the next command that changes the project refuses with the text above.

Run that same rollback again; the marker lets it through, and it finishes what the first one started. If the savepoint itself is the problem, its data damaged or a service in it never healthy, roll back to another one: with no earlier state to protect, the marker lets a rollback to any savepoint of the session and compose project through.

**Recovering takes no safety snapshot**, whichever savepoint the hint names: it would capture half-restored volumes and call them an undo. If the recovery fails, the marker stays until you run it again.

**A recovery to a safety snapshot that keeps failing** takes none of its own. Its marker still names that snapshot, and from there a rollback to any savepoint passes too.

Removing the marker by hand, and a marker that does not read, are the compose provider's: [The interrupted-rollback marker on the daemon](../providers/compose/rollback_and_deployment.md#the-interrupted-rollback-marker-on-the-daemon).

## The way back from an interrupted rollback is gone

**Symptom.** A rollback is refused by the marker, but the savepoint its error names to recover with is not in `arcave savepoint list --include-safety-snapshots`, or the session it names is gone:

Error: `rollback to savepoint … was interrupted`. It ends with the `arcave rollback` command that recovers.

**What happened.** `savepoint remove` and `session remove` do not read the marker, and `gc` goes on when it cannot read it. While it stood, one of them deleted the way back: its safety snapshot, removed by id or retired by gc (under `retain_recent: 0`, or after a newer one), or the session it names. No data is damaged, but the marker still names what is gone and still refuses a rollback to any other savepoint.

**The remedy.** Take the environment down, which clears this compose project's marker, then bring it up from a savepoint you have:

```shell
arcave down --force
arcave up 019e843e-1650-7000-8000-000000000000
```

## Related docs

* [The interrupted-rollback marker](../internals/guarantees.md#the-interrupted-rollback-marker) — the marker an interrupted rollback leaves, and why.
* [Troubleshooting](troubleshooting.md) — every other error, by its text.
