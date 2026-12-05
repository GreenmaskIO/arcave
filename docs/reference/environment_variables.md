---
title: Environment variables
description: The ARCAVE_ variables arcave reads — every config key has one — ARCAVE_COMPOSE_PROJECT_NAME, ARCAVE_PROJECT_NAME, ARCAVE_SESSION, ARCAVE_FORMAT, ARCAVE_PROGRESS and ARCAVE_ENCRYPTION_KEY.
keywords: [arcave environment variables, ARCAVE_COMPOSE_PROJECT_NAME, ARCAVE_PROJECT_NAME, ARCAVE_SESSION, ARCAVE_FORMAT, ARCAVE_PROGRESS, ARCAVE_ENCRYPTION_KEY, config keys, docker compose]
---

# Environment variables

A config key is set in the environment as `ARCAVE_<KEY>`, with dots replaced by underscores: `ARCAVE_LOG_LEVEL` feeds `log.level`. An environment variable beats `.arcave/config.yaml` and loses to a flag you actually passed.

## Which keys a variable reaches

Every key of the config, whether or not the file carries it: arcave binds each one to its `ARCAVE_<KEY>` variable at start, so `ARCAVE_BACKENDS_CDC_RESTORE_MODE=wipe` sets `backends.cdc.restore_mode` in a project whose file has no `backends` section at all. A variable naming no config key is ignored.

```shell
ARCAVE_SNAPSHOT_BACKEND=cdc arcave -p myapp savepoint create nightly
ARCAVE_CAPTURE_MODE=pause arcave -p myapp savepoint create no-restart
ARCAVE_CAPTURE_HOOKS_ON_ERROR=continue arcave -p myapp savepoint create past-a-broken-hook
```

No variable reaches the file `arcave init` writes — it is a template of the defaults and `--name`; `ARCAVE_LOG_LEVEL` and `ARCAVE_LOG_FORMAT` steer only its own log.

## `ARCAVE_COMPOSE_PROJECT_NAME`

The compose provider's: see [`ARCAVE_COMPOSE_PROJECT_NAME`](../providers/compose/configuration.md#arcave_compose_project_name).

## `ARCAVE_PROJECT_NAME`

The storage tenant `project.name`, by the rule every config key follows: the segment of the store path that keeps two projects sharing one storage location apart. It names no compose project. Exporting it moves every command that opens the store — the `session` commands and `gc` included — to another tenant, where the savepoints taken under the old one are not seen.

## `ARCAVE_SESSION`

The session a command works in, by id or by name — the same thing `--session` names, and beaten by it. It is not a config key. Unset, a command works in the current session `arcave session set` chose, else in `baseline`. See [`arcave session`](cli/session.md#naming-the-session-a-command-works-in).

```shell title="Work in one session for the rest of the shell"
export ARCAVE_SESSION=feat/add-new-table
arcave -p myapp savepoint create step-1
```

For [`arcave mcp`](cli/mcp.md) it pins the server: every tool call given no `session` works in that session, and `session_set` and `session_unset` are refused.

## `ARCAVE_FORMAT` and `ARCAVE_PROGRESS`

How a run prints its result and shows its progress — the same things `--format` and `--progress` name, and beaten by them. Neither is a config key: they describe one run's output, not the project.

| Variable | Values | Unset |
|---|---|---|
| `ARCAVE_FORMAT` | `auto`, `json`, `text` | `auto`: text on a terminal stdout, else JSON |
| `ARCAVE_PROGRESS` | `auto`, `tty`, `log`, `json` | `auto`: the live tree on a terminal stderr with `log.format: text`, else log records |

```shell title="JSON results on a terminal, for the rest of the shell"
export ARCAVE_FORMAT=json
```

See [Output and exit codes](output.md).

## `ARCAVE_ENCRYPTION_KEY`

The store key, `encryption.key`: a secret [`arcave init`](cli/init.md) never writes, read from the environment like every key. A `key:` in the file is the fallback. See [`encryption`](configuration.md#encryption).

## Variables that are not arcave's

`ARCAVE_VERSION`, `ARCAVE_INSTALL_DIR` and `ARCAVE_BASE_URL` belong to the install script, not to the CLI.

The Docker variables are the compose provider's: see [Docker's variables](../providers/compose/configuration.md#dockers-variables).

## Next step

[Output and exit codes](output.md) — what a command writes, and where.
