---
title: Glossary
description: Every term the arcave documentation uses, in a line or two, with the page that owns it — the terms of arcave itself, and the ones that belong to Docker Compose projects.
keywords: [arcave glossary, savepoint, rollback, session, safety snapshot, capture mode, backend, docker compose]
---

# Glossary

Each term means one thing everywhere in the documentation. The page named last is where it is explained in full.

## arcave

| Term | Meaning | Explained in |
|---|---|---|
| arcave project | The storage tenant, `project.name` in `.arcave/config.yaml`. It scopes the store, so several compose projects can share one storage path. | [Environments and projects](../concepts/environments_and_projects.md) |
| `baseline` | The default session. The first `savepoint create` creates it; until then it does not exist. | [Sessions](../concepts/sessions.md) |
| current session | The session a command works in when neither `--session` nor `ARCAVE_SESSION` names one. `arcave session set` records it, on this host only. | [Sessions](../concepts/sessions.md) |
| fork | A copy of a whole session as a new one: `arcave session create --from`. | [Fork and rollback](../concepts/sessions.md#fork-and-rollback) |
| gc | `arcave gc`: deletes what no remaining savepoint uses and retires old safety snapshots. It runs only when you run it. | [`arcave gc`](cli/gc.md) |
| inflight marker | The record that a rollback is in progress, or died in progress. While it stands, every command that changes the compose project is refused, except the recovery. | [The interrupted-rollback marker](../internals/guarantees.md#the-interrupted-rollback-marker) |
| `latest` | A reserved word: the most recently created savepoint. | [Savepoint id, name, and `latest`](../concepts/savepoints.md#savepoint-id-name-and-latest) |
| rollback | Returning the environment to a savepoint. | [`arcave rollback`](cli/rollback.md) |
| safety snapshot | An ordinary savepoint a rollback takes of the live state before overwriting it. It is replayed if the rollback fails, and rolling back to its id undoes the rollback. | [Safety snapshot](../concepts/rollback.md#safety-snapshot) |
| savepoint | A consistent snapshot of the whole environment, addressed by id or by name. | [Savepoints](../concepts/savepoints.md) |
| session | An independent line of savepoints inside an arcave project: stored state, not a running environment. | [Sessions](../concepts/sessions.md) |
| store | Where savepoint data lives: a local directory, an S3 bucket, an Azure container or an SFTP server. | [Storage and encryption](../concepts/storage.md) |

## Docker Compose projects

| Term | Meaning | Explained in |
|---|---|---|
| backend | How one kind of data is captured and stored: `fullcopy` or `cdc` for volumes, `dedupcopy` or `fullcopy` for container filesystems. | [Backends](../providers/compose/backends.md) |
| capture label | An `arcave.*` label in the compose file that leaves something out of a savepoint, picks a backend, sets a capture mode or declares a hook. | [Capture labels](../providers/compose/capture_labels.md) |
| capture mode | How a service is held still while a savepoint copies its data: `stop`, `pause` or `live`. | [Capture modes](../providers/compose/capture_modes.md) |
| capture policy | What a savepoint captures: everything by default, narrowed by capture labels and the `capture` config keys. | [What you choose to capture](../providers/compose/what_a_savepoint_holds.md#what-you-choose-to-capture) |
| compose project | What arcave acts on: the project `docker compose ls` lists, named with `-p` or `ARCAVE_COMPOSE_PROJECT_NAME`. | [Environments and projects](../concepts/environments_and_projects.md) |
| compose specification | The Docker Compose spec of the project as it was running. Every savepoint records it, and a rollback rebuilds the project from it. | [Rollback and deployment](../providers/compose/rollback_and_deployment.md) |
| container filesystem | What a service wrote outside all of its mounts; Docker's name for it is the writable layer. | [What a savepoint holds](../providers/compose/what_a_savepoint_holds.md) |
| deployment | What a rollback or an `arcave up` built on the daemon, recorded in the containers' labels. `arcave status` reads it. | [A deployment lives in the daemon](../providers/compose/rollback_and_deployment.md#a-deployment-lives-in-the-daemon) |
| hook | A command arcave runs inside a service's containers before or after a capture. | [Hooks](../providers/compose/hooks.md) |
