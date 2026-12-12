---
title: arcave session remove
description: Remove an arcave session and everything under it — its savepoints and the data they name.
keywords: [arcave session remove, session, delete, docker compose, savepoint]
---

import Tabs from '@theme/Tabs';
import TabItem from '@theme/TabItem';

# arcave session remove

Removes a session and everything under it — its savepoints, and the backend data they name.

```text title="Synopsis"
arcave session remove [--force] <id|name>
```

## Flags

| Flag | Default | Description |
|---|---|---|
| `--force` | | Also remove `baseline`, the current session, or a directory still `cloning` or `unknown`. |

Global flags apply — see [the CLI reference](index.md#global-flags).

## What it removes

**The running compose project is left alone.** Deleting the session a compose project was rolled back from does not stop it or touch its volumes; only the savepoints go.

`baseline` is refused unless `--force` is given; with it, it is deleted whole, like any session, and the next `savepoint create` makes it anew, with a new id. A session an interrupted rollback names is deleted like any other: the marker is not read, and recovering then goes as [The way back from an interrupted rollback is gone](../interrupted_rollback.md#the-way-back-from-an-interrupted-rollback-is-gone) says.

The current session is refused unless `--force` is given; with it, the session is deleted and `.arcave/current_session` is cleared, so commands that name no session work in `baseline` again. A pointer that cannot be cleared does not fail the removal: the result carries a notice under `notices` that the deleted session is still the current one.

A session directory without a record — `failed`, `incomplete`, `cloning` or `unknown` in [`session list --all`](session_list.md#status) — is removed by its id. A `cloning` one is refused unless `--force` is given: no fork can be running in this project directory while `session remove` holds the lock, so a `cloning` tree there is one whose fork was killed; `--force` deletes it without waiting the 30 minutes for it to turn `failed`. An `unknown` one is refused unless `--force` too: arcave cannot tell that nothing is writing it.

## Output

```shell
arcave session remove feat/add-new-table
```

<Tabs groupId="output">
<TabItem value="terminal" label="Terminal" default>

```text title="stdout"
Removed session 019a0c2f-4a6d-7e4b-9a2c-1d5e8b7a4c31 · freed 292 MB
```

</TabItem>
<TabItem value="json" label="JSON">

```json title="stdout"
{"session": "019a0c2f-4a6d-7e4b-9a2c-1d5e8b7a4c31", "removed": true, "freed_bytes": 291585156}
```

</TabItem>
</Tabs>

| Field | Meaning |
|---|---|
| `session` | The id of the session removed. |
| `removed` | `true` when it went. |
| `freed_bytes` | Its `size_bytes`, measured just before it went. |
| `notices` | Omitted unless the removal left something to act on: a removed current session whose pointer could not be cleared. Run `arcave session unset`. |

## Errors

- **`session not found`:** check `arcave session list --all`.
- **`… sessions are named …`:** name it by id.
- **`the default session cannot be deleted; pass --force to delete it, every savepoint it holds included; the next savepoint create makes it anew`:** `--force` deletes it.
- **`session is still being cloned`:** if no fork is running, `--force`.
- **`session tree status is unknown`:** if nothing is writing it, `--force`.
- **`session is the current session`:** switch away first, or `--force`.
- **`the session is partly removed`:** run it again with the session id.
- **`another arcave command is already running in this project`:** wait for it to finish.

## Next step

[`arcave gc`](gc.md) — give back the space shared data no remaining session uses.
