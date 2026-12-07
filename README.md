# [arcave](https://www.greenmask.io/docs/arcave?utm_source=github&utm_medium=repo&utm_campaign=oss)

<a href="https://www.greenmask.io/docs/arcave?utm_source=github&utm_medium=repo&utm_campaign=oss">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/arcave-lockup-brand-on-dark-safe.svg">
    <img src="docs/assets/arcave-lockup-brand-on-light-safe.svg" alt="arcave" width="520">
  </picture>
</a>

## Ephemeral environments and branching on the infrastructure you already run

**arcave** saves the whole live state of a running environment — its data, its services and its configuration — and puts it back in one command. Get your environment to the state you want, save it, and come back to it whenever you need.

It works with whatever services your environment runs. Today arcave works with Docker.

![arcave: savepoint, break, rollback](docs/assets/demo/base-cycle.gif)

> [!WARNING]
> arcave is in heavy development. We are actively refining its commands, output
> and storage format, and will likely introduce major breaking changes prior to
> a stable release.

[![Discord](https://img.shields.io/discord/1179422525294399488?label=Discord&logo=discord)](https://discord.com/invite/rKBKvDECfd)

[![Documentation](https://img.shields.io/badge/docs-latest-blue)](https://www.greenmask.io/docs/arcave?utm_source=github&utm_medium=repo&utm_campaign=oss)
[![License](https://img.shields.io/github/license/GreenmaskIO/arcave)](LICENSE)
[![GitHub Release](https://img.shields.io/github/v/release/GreenmaskIO/arcave)](https://github.com/GreenmaskIO/arcave/releases/latest)
[![GitHub Downloads (all assets, all releases)](https://img.shields.io/github/downloads/GreenmaskIO/arcave/total)](https://github.com/GreenmaskIO/arcave/releases)


## Key Features

*   **Whole-project savepoints**: One savepoint holds every volume, every container's filesystem, and the compose spec the project was running under.
*   **[Environments from any savepoint](https://www.greenmask.io/docs/arcave/reference/cli/up?utm_source=github&utm_medium=repo&utm_campaign=oss)**: `arcave down` removes the environment, and `arcave up` builds it again from any savepoint.
*   **[Sessions and branching](https://www.greenmask.io/docs/arcave/reference/cli/session?utm_source=github&utm_medium=repo&utm_campaign=oss)**: Independent lines of savepoints inside one project. Fork a session to branch off it.
*   **[Rollback with a way back](https://www.greenmask.io/docs/arcave/reference/cli/rollback?utm_source=github&utm_medium=repo&utm_campaign=oss)**: A rollback first saves the state it replaces, and restores it automatically if the rollback fails.
*   **[Consistent capture](https://www.greenmask.io/docs/arcave/providers/compose/capture_modes?utm_source=github&utm_medium=repo&utm_campaign=oss)**: Services are stopped for a savepoint by default, so nothing is captured mid-write. A service can be paused instead — no restart, a crash-consistent copy — and [hooks](https://www.greenmask.io/docs/arcave/providers/compose/hooks?utm_source=github&utm_medium=repo&utm_campaign=oss) run a checkpoint in the container first.
*   **[Deduplicated, incremental on demand](https://www.greenmask.io/docs/arcave/providers/compose/backends?utm_source=github&utm_medium=repo&utm_campaign=oss)**: Container filesystems and images are deduplicated by default. The `cdc` backend captures only what changed in a volume since the last savepoint.
*   **[Your storage, encrypted](https://www.greenmask.io/docs/arcave/reference/configuration?utm_source=github&utm_medium=repo&utm_campaign=oss#storage)**: Savepoints live in a local directory, S3, Azure Blob or on an SFTP server, [optionally encrypted](https://www.greenmask.io/docs/arcave/reference/configuration?utm_source=github&utm_medium=repo&utm_campaign=oss#encryption) with your [age](https://age-encryption.org) key before they leave the host.
*   **[Built for agents](https://www.greenmask.io/docs/arcave/reference/mcp/?utm_source=github&utm_medium=repo&utm_campaign=oss)**: `arcave mcp` serves savepoints, rollback and sessions as MCP tools, so an agent checkpoints before it acts and rolls back when validation fails.
*   **[Any compose project, plain Docker or Podman](https://www.greenmask.io/docs/arcave/providers/compose/requirements?utm_source=github&utm_medium=repo&utm_campaign=oss)**: Postgres, MySQL, Kafka, Redis, MinIO, your own services. No ZFS, no copy-on-write filesystem, no daemon to reconfigure.

## Use Cases

*   **[Testing destructive migrations](https://www.greenmask.io/docs/arcave/use_cases/migration_testing?utm_source=github&utm_medium=repo&utm_campaign=oss)**: Run the migration against real data, again and again, until it is right. The reset is one command.
*   **[Prod-like data](https://www.greenmask.io/docs/arcave/use_cases/prod_like_data?utm_source=github&utm_medium=repo&utm_campaign=oss)**: Put an anonymized subset of production into the environment once, save it, and start every piece of work from that copy.
*   **[Rolling back data, not code](https://www.greenmask.io/docs/arcave/use_cases/stateless_services?utm_source=github&utm_medium=repo&utm_campaign=oss)**: Keep the databases in a compose project arcave saves and the services you rebuild beside it.
*   **[An agent in a sandbox](https://www.greenmask.io/docs/arcave/use_cases/agent_sandbox?utm_source=github&utm_medium=repo&utm_campaign=oss)**: Give an autonomous agent a checkpoint per attempt, and a failed iteration costs a rollback instead of a rebuild.
*   **[A session per git branch](https://www.greenmask.io/docs/arcave/use_cases/session_per_branch?utm_source=github&utm_medium=repo&utm_campaign=oss)**: A session per feature branch, forked off a shared baseline and switched by name.

Each one is a step-by-step walkthrough: [all use cases](https://www.greenmask.io/docs/arcave/use_cases/?utm_source=github&utm_medium=repo&utm_campaign=oss).

## Quick Start

```shell
# 1. Install the binary
curl -fsSL https://greenmask.io/arcave/install.sh | bash

# 2. Bring your compose project up and initialise arcave in it
docker compose up -d
arcave init
export ARCAVE_COMPOSE_PROJECT_NAME=myapp     # as `docker compose ls` names it

# 3. Save the state you want to come back to
arcave savepoint create before-migration

# 4. ...run the migration, the experiment, the agent...

# 5. Go back to it
arcave rollback before-migration
```

For more details, visit the [Documentation](https://www.greenmask.io/docs/arcave?utm_source=github&utm_medium=repo&utm_campaign=oss) — start with [Getting started](https://www.greenmask.io/docs/arcave/getting_started?utm_source=github&utm_medium=repo&utm_campaign=oss), and read the [Limitations](https://www.greenmask.io/docs/arcave/reference/limitations?utm_source=github&utm_medium=repo&utm_campaign=oss) before you build a workflow on arcave.

## Supported Providers

A provider is the kind of environment arcave saves and restores.

| Provider | Status |
|---|---|
| [Docker Compose](https://www.greenmask.io/docs/arcave/providers/compose/overview?utm_source=github&utm_medium=repo&utm_campaign=oss) — on Docker or Podman | Supported |
| Other providers | In development |

## Requirements

*   **Docker 25 or newer, or Podman**, with the daemon reachable by the user running arcave.
*   **Linux or macOS.** There is no Windows build.

The full list is in [Requirements](https://www.greenmask.io/docs/arcave/providers/compose/requirements?utm_source=github&utm_medium=repo&utm_campaign=oss).

## Powered by

[![JetBrains logo.](https://resources.jetbrains.com/storage/products/company/brand/logos/jetbrains.svg)](https://jb.gg/OpenSource)
