<a href="https://www.greenmask.io/docs/arcave?utm_source=github&utm_medium=repo&utm_campaign=oss">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/arcave-lockup-brand-on-dark-safe.svg">
    <img src="docs/assets/arcave-lockup-brand-on-light-safe.svg" alt="arcave" width="520">
  </picture>
</a>

**Save the whole state of a running environment, and come back to it in one command.**

[![Documentation](https://img.shields.io/badge/docs-latest-blue)][docs]
[![License](https://img.shields.io/github/license/GreenmaskIO/arcave)](LICENSE)
[![GitHub Release](https://img.shields.io/github/v/release/GreenmaskIO/arcave)](https://github.com/GreenmaskIO/arcave/releases/latest)
[![GitHub Downloads (all assets, all releases)](https://img.shields.io/github/downloads/GreenmaskIO/arcave/total)](https://github.com/GreenmaskIO/arcave/releases)
[![Discord](https://img.shields.io/discord/1179422525294399488?label=Discord&logo=discord)][discord]

## What is arcave?

Git takes your code back to any commit. It does not take back what the code runs against: the databases, queues and storage of your environment, and the data in them.

**arcave** does that. It saves the whole state of a running environment — its data, its services and its configuration — puts it back in one command, and branches off any saved point.

It works with any services on the infrastructure you already run, and needs no complex setup. [Docker Compose][compose] is the only provider today, others are in progress.

> [!TIP]
> Read [Meet arcave][meet-arcave]: what it is, why it exists and where it is going.

See the [use cases][use-cases].

![arcave: savepoint, break, rollback](docs/assets/demo/base-cycle.gif)

> [!WARNING]
> arcave is in heavy development. We are actively refining its commands, output
> and storage format, and will likely introduce major breaking changes prior to
> a stable release.

## Quick start

Follow [Getting started][getting-started]: a five-minute walkthrough with a video of the whole cycle, from the first savepoint to a rollback.

Runnable scenarios are in [examples](examples/README.md).

## Features

*   **[Whole-environment savepoints][what-a-savepoint-holds]**: volumes, container filesystems, images and the compose spec, all by default.
*   **[Incremental savepoints and rollbacks][backends]**: content-defined chunking on [restic](https://restic.net), so a savepoint and a rollback move only what changed.
*   **[Deduplication][images-and-layers]**: images and container filesystems are deduplicated within a session.
*   **[Safety snapshots][rollback]**: a rollback first saves the current state, so you can go back.
*   **[Consistent capture][capture-modes]**: services are stopped or paused, so nothing is saved mid-write.
*   **[Hooks][hooks]**: run a command in a service before and after a savepoint, such as a database checkpoint.
*   **[Sessions and branching][sessions]**: a session is a separate history of savepoints, for example one per git branch. Start a new session as a copy of another, and switch between them.
*   **[Environment from any savepoint][up]**: tear the environment down and bring it back from any savepoint.
*   **[Optional labels][capture-labels]**: set a volume's backend, or exclude a cache, an image or a service, with `arcave.*` labels.
*   **[Storage agnostic][storage]**: a local directory, S3, Azure Blob or SFTP.
*   **[Encryption][encryption]**: savepoints are encrypted before they leave the host.
*   **[MCP server][mcp]** for AI agents.

## How it works

arcave reads the running environment from Docker. A savepoint stops or pauses the services, copies their volumes, container filesystems, images and the compose spec to the storage, and resumes them. A rollback saves the current state, then restores the environment from the savepoint. With the `cdc` backend it writes back only the data that changed.

More in [How arcave works][how-it-works].

## Requirements

*   **Docker 25 or newer, or Podman**, with the daemon reachable by the user running arcave.
*   **Linux or macOS.** There is no Windows build.

The full list is in [Requirements][requirements].

## Powered by

[![JetBrains logo.](https://resources.jetbrains.com/storage/products/company/brand/logos/jetbrains.svg)](https://jb.gg/OpenSource)

[docs]: https://www.greenmask.io/docs/arcave?utm_source=github&utm_medium=repo&utm_campaign=oss
[meet-arcave]: https://www.greenmask.io/blog/meet-arcave?utm_source=github&utm_medium=repo&utm_campaign=oss
[getting-started]: https://www.greenmask.io/docs/arcave/getting_started?utm_source=github&utm_medium=repo&utm_campaign=oss
[use-cases]: https://www.greenmask.io/docs/arcave/use_cases/?utm_source=github&utm_medium=repo&utm_campaign=oss
[discord]: https://discord.com/invite/rKBKvDECfd
[what-a-savepoint-holds]: https://www.greenmask.io/docs/arcave/providers/compose/what_a_savepoint_holds?utm_source=github&utm_medium=repo&utm_campaign=oss
[rollback]: https://www.greenmask.io/docs/arcave/reference/cli/rollback?utm_source=github&utm_medium=repo&utm_campaign=oss
[up]: https://www.greenmask.io/docs/arcave/reference/cli/up?utm_source=github&utm_medium=repo&utm_campaign=oss
[sessions]: https://www.greenmask.io/docs/arcave/concepts/sessions?utm_source=github&utm_medium=repo&utm_campaign=oss
[capture-modes]: https://www.greenmask.io/docs/arcave/providers/compose/capture_modes?utm_source=github&utm_medium=repo&utm_campaign=oss
[hooks]: https://www.greenmask.io/docs/arcave/providers/compose/hooks?utm_source=github&utm_medium=repo&utm_campaign=oss
[capture-labels]: https://www.greenmask.io/docs/arcave/providers/compose/capture_labels?utm_source=github&utm_medium=repo&utm_campaign=oss
[images-and-layers]: https://www.greenmask.io/docs/arcave/providers/compose/images_and_layers?utm_source=github&utm_medium=repo&utm_campaign=oss
[backends]: https://www.greenmask.io/docs/arcave/providers/compose/backends?utm_source=github&utm_medium=repo&utm_campaign=oss
[storage]: https://www.greenmask.io/docs/arcave/reference/configuration?utm_source=github&utm_medium=repo&utm_campaign=oss#storage
[encryption]: https://www.greenmask.io/docs/arcave/reference/configuration?utm_source=github&utm_medium=repo&utm_campaign=oss#encryption
[mcp]: https://www.greenmask.io/docs/arcave/reference/mcp/?utm_source=github&utm_medium=repo&utm_campaign=oss
[how-it-works]: https://www.greenmask.io/docs/arcave/internals/how_it_works?utm_source=github&utm_medium=repo&utm_campaign=oss
[compose]: https://www.greenmask.io/docs/arcave/providers/compose/overview?utm_source=github&utm_medium=repo&utm_campaign=oss
[requirements]: https://www.greenmask.io/docs/arcave/providers/compose/requirements?utm_source=github&utm_medium=repo&utm_campaign=oss
