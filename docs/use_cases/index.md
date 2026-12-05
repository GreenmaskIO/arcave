---
title: Use cases
description: What arcave savepoints are good for — prod-like data, services you rebuild, destructive migration testing, an agent in a sandbox and a session per git branch.
keywords: [arcave use cases, savepoint workflow, agent sandbox, database branching, migration testing, docker compose, Open-Source, Greenmask]
---

# Use cases

A savepoint holds the whole environment, not one database, and a rollback puts all of it back. Each page below is a walkthrough of one situation where that helps.

| If you want to | Read |
|---|---|
| Work on an anonymized copy of production | [Prod-like data](prod_like_data.md) |
| Roll back the databases while you rebuild the services around them | [Rolling back data, not code](stateless_services.md) |
| Run a destructive migration against real data until it is right | [Testing destructive migrations](migration_testing.md) |
| Give an agent a checkpoint per attempt, in a Docker Sandbox or on the host | [An agent in a sandbox](agent_sandbox.md) |
| Keep a separate state of the environment per feature branch | [A session per git branch](session_per_branch.md) |

Each walkthrough runs a directory of [`examples`](https://github.com/GreenmaskIO/arcave/tree/main/examples) in the arcave repository.

A savepoint and a rollback both stop the compose project and start it again. This is not zero-downtime branching.

## Related docs

* [How arcave works](../internals/how_it_works.md) — what a savepoint and a rollback do.
* [Pruning savepoints](../concepts/pruning_savepoints.md) — keeping the savepoints from filling the disk.
* [Snapshot backends](../providers/compose/backends.md) — `fullcopy` or `cdc`, for when you take savepoints often.
* [Limitations](../reference/limitations.md) — where these workflows stop working.
