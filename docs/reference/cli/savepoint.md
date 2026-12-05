---
title: arcave savepoint
description: Create, list and remove arcave savepoints — the snapshots of a compose project that a rollback returns to.
keywords: [arcave savepoint, savepoint create, savepoint list, savepoint remove, docker compose]
---

# arcave savepoint

Creates, lists and removes [savepoints](../../concepts/savepoints.md) of the compose project, in the session the command works in — see [Naming the session a command works in](session.md#naming-the-session-a-command-works-in).

```text title="Synopsis"
arcave savepoint create [name] [--name <name>] [--description <text>]
arcave savepoint list [--include-safety-snapshots] [--sort desc|asc]
arcave savepoint remove [id|name...] [--retain-recent <n>] [--retain-for <duration>] [--before-date <timestamp>] [--dry-run]
```

| Command | What it does |
|---|---|
| [`savepoint create`](savepoint_create.md) | Captures a savepoint of the environment. |
| [`savepoint list`](savepoint_list.md) | Prints the committed savepoints, newest first. |
| [`savepoint remove`](savepoint_remove.md) | Deletes savepoints by id or name, or by retention rules. |

## Next step

[`arcave savepoint create`](savepoint_create.md) — capture the first savepoint.
