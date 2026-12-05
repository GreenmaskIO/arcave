---
title: Environments and projects
description: The environment arcave acts on, named per command with -p, against the arcave project, the storage tenant set by project.name — and one writer per project.
keywords: [arcave environment, arcave project, storage tenant, project.name, -p, ARCAVE_PROJECT_NAME]
---

# Environments and projects

**The compose project** is what arcave acts on — what `docker compose ls` lists. You name it per invocation with `-p/--project-name` or `ARCAVE_COMPOSE_PROJECT_NAME`. It is deliberately **not** a config key: one directory may hold several compose projects, and a persisted name would pin arcave to one of them.

**The arcave project** is the *storage tenant* — `project.name` in `.arcave/config.yaml`. It scopes the savepoint store, so several compose projects can share one configured storage path without colliding.

They are frequently the same string. They do not have to be.

:::warning
`ARCAVE_PROJECT_NAME` is the `project.name` config key, the storage tenant, not the compose project: exporting it retargets the store. The compose project's variable is `ARCAVE_COMPOSE_PROJECT_NAME` — see [Environment variables](../reference/environment_variables.md).
:::

## Limits

### One writer per project

Only one command that changes something — `savepoint create`, `rollback`, `up`, `down`, `savepoint remove`, `arcave gc`, `session create`, `remove`, `set` or `unset` — runs in a project at a time. A second one on the same machine fails right away rather than waiting:

```text
another arcave command is already running in this project
```

Commands that only read — `savepoint list`, `session list`, `session current`, `savepoint remove --dry-run` — always run.

Machines sharing one store take turns per session: a command that finds the session held by another machine waits up to 60 seconds, then fails naming the holder. See [One session at a time across hosts](../internals/guarantees.md#one-session-at-a-time-across-hosts). The one thing not to run on a shared store while another machine works in the same session is a deleting `arcave gc`, see [gc on a shared store](garbage_collection.md#gc-on-a-shared-store).

## Reference

* [Global flags](../reference/cli/index.md#global-flags) — `-p` and `--session`.
* [`project`](../reference/configuration.md#project) — the config key.
* [Environment variables](../reference/environment_variables.md) — `ARCAVE_PROJECT_NAME` and the rest.
* [Naming the project](../providers/compose/configuration.md#naming-the-project) — what the compose provider takes `-p` for.
