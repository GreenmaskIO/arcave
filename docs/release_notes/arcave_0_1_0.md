---
title: arcave 0.1.0
description: The first release of arcave — whole-environment savepoints and rollback, sessions and branching, encrypted storage of your own, and MCP tools for agents.
keywords: [arcave release notes, 0.1.0, first release, ephemeral environments, savepoint, rollback, sessions, Open-Source, Greenmask]
---

# v0.1.0

arcave 0.1.0 was released on 2026-12-10. It is the first release of arcave: ephemeral environments and branching on the infrastructure you already run.

arcave grows out of [Greenmask](https://github.com/GreenmaskIO/greenmask). Greenmask provisions databases at the logical level: an anonymized subset of production, dumped and restored. arcave provisions at the physical level, and the whole infrastructure rather than one database. That matters more now that agents write the code: they need environments close to production, and development already runs on infrastructure of its own, not on production's.

arcave saves the whole live state of a running environment — its data, its services and its configuration — and puts it back in one command. [Docker Compose](../providers/compose/overview.md) is the one provider supported so far.

:::warning

arcave is in heavy development. We are actively refining its commands, output and storage format, and will likely introduce major breaking changes prior to a stable release.

:::

![arcave: savepoint, break, rollback](../assets/demo/base-cycle.gif)

```shell
arcave savepoint create before-migration
# ...run the migration, the test suite, the agent...
arcave rollback before-migration
```

## What arcave does

- **[Whole-project savepoints](../concepts/savepoints.md)**: every volume, every container's filesystem and the compose spec, in one savepoint.
- **[Rollback with a way back](../concepts/rollback.md)**: a rollback first saves the state it replaces, and restores it if it fails.
- **[Environments from any savepoint](../reference/cli/up.md)**: `arcave down` removes the environment, `arcave up` builds it again.
- **[Sessions and branching](../concepts/sessions.md)**: independent lines of savepoints in one project; fork one to branch off it.
- **[Consistent capture](../providers/compose/capture_modes.md)**: services are stopped for a savepoint by default, or paused, with hooks to checkpoint first.
- **[Incremental volume backups](../providers/compose/backends.md)**: the `cdc` backend, built on [restic](https://restic.net), writes only the chunks of a volume that changed since the last savepoint.
- **[Deduplicated images and container layers](../providers/compose/images_and_layers.md)**: an image and the data containers' writable layers share are stored once in your storage, however many savepoints hold them.
- **[Your storage, encrypted](../concepts/storage.md)**: a local directory, S3, Azure Blob or SFTP, optionally encrypted with your age key — the post-quantum keys `age-keygen` makes by default as well as X25519 ones.
- **[Built for agents](../reference/mcp/index.md)**: `arcave mcp` serves savepoints, rollback and sessions as MCP tools.

It is made for [testing destructive migrations, prod-like data, agents in a sandbox and a session per git branch](../use_cases/index.md), each a step-by-step walkthrough.

## Get started

```shell
curl -fsSL https://greenmask.io/arcave/install.sh | bash
```

Then follow [Getting started](../getting_started.md). arcave runs on Linux and macOS, against Docker 25 or newer, or Podman; see [Requirements](../providers/compose/requirements.md) and [Limitations](../reference/limitations.md).

## Since alpha.7

**Breaking changes**

- **The default session is named `default`, not `baseline`, and is an ordinary session.** It has an id and a record of its own, made by the first `savepoint create` in it. Until then `savepoint list` and `session list` show nothing for it, `down` still works, and every other command naming it is refused. `session remove --force default` deletes it whole; the next `savepoint create` makes it anew. An alpha's `baseline` has no record, so it is not a session any more: only `session list --all` shows it. See [Sessions](../concepts/sessions.md).
- **One provider flag.** `--compose-progress` is `--provider-progress`; `--wait-timeout` and `--stop-timeout` are gone, and `compose.wait_timeout` and `compose.stop_timeout` are set in the config file or through `ARCAVE_COMPOSE_*`. See [Flags](../providers/compose/configuration.md#flags).
- **A custom restic `image` needs `/bin/sh`, `cat` and `sleep` under every transport**, and `mkfifo` under `stdio` as before. The stock image has them. See [`backends.cdc`](../providers/compose/configuration.md#backendscdc).

**New**

- **The post-quantum age keys `age-keygen` makes by default** (`AGE-SECRET-KEY-PQ-1…`) are accepted beside X25519 ones. A store keeps the key it was first written with: an X25519 store opens with its key, and a post-quantum key for it is refused. A post-quantum key adds about 1.6 KiB to every stored object. See [`encryption`](../reference/configuration.md#encryption).
- **`status` warns `head-session-gone`** when the head marker names a session the store does not hold, as after the store was made anew; the next savepoint then records no parent. See [What the warnings say](../reference/cli/status.md#what-the-warnings-say).

**Fixed**

- **A killed arcave leaves no container of its own.** The one-shot containers that move volume data stop and are removed by the daemon once the arcave that ran them is gone, so they no longer hold up `arcave down` or `docker compose down -v`. See [Interrupted rollback](../reference/interrupted_rollback.md).
- **No false warnings after a rollback rebuilt a multi-replica service**: a savepoint no longer warns that replicas run on another image than compose created them from, nor, on Podman, that they differ in networks.
- **The text log is colored only on a terminal**: a log written to a file carries no color.

## Thanks

To everyone who ran the alphas and told us where they broke. Tell us what you build with it: [Discord](https://discord.com/invite/rKBKvDECfd), [Issues](https://github.com/GreenmaskIO/arcave/issues), [Documentation](../index.md).
