---
title: Getting started
description: A walkthrough you can follow from start to finish — a one-file Docker Compose project with PostgreSQL, a savepoint, a dropped table, and one command that brings it back. Then the same on your own project.
keywords: [arcave quickstart, getting started, savepoint, rollback, docker compose, tutorial, Open-Source, Greenmask]
---

# Getting started

You have a Docker Compose project with data in it. arcave saves the state of that project — a **savepoint** — and puts it back with one command — a **rollback**.

This page walks the whole cycle on a project small enough to read: one PostgreSQL. It takes about five minutes, and every command is on the page.

<video src={require('./assets/demo/getting-started.mp4').default} autoPlay loop muted playsInline controls width="100%" />

## Before you start

* Docker 25 or newer with Compose — [Desktop](https://docs.docker.com/desktop/) or [Engine](https://docs.docker.com/engine/install/).
* [arcave](installation.md).

## 1. Create the project

Make an empty directory and save this file in it as `compose.yaml`:

```yaml title="compose.yaml"
name: myapp
services:
  postgres:
    image: postgres:16
    environment:
      POSTGRES_PASSWORD: demo
      POSTGRES_DB: demo
    volumes:
      - pgdata:/var/lib/postgresql/data
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -h 127.0.0.1 -U postgres"]
      interval: 3s
      retries: 10

volumes:
  pgdata: {}
```

There is nothing of arcave in it: it is an ordinary compose file. The same file is [`examples/getting-started`](https://github.com/GreenmaskIO/arcave/tree/main/examples/getting-started) in the arcave repository.

## 2. Start it and add some data

```shell title="Docker Compose"
docker compose up -d --wait
docker compose exec postgres psql -U postgres demo -c \
  "create table notes as select g as id, 'note ' || g as text from generate_series(1, 5) g"
```

This is the state you will come back to: a table `notes` with five rows.

## 3. Set arcave up

```shell title="arcave"
arcave init
export ARCAVE_COMPOSE_PROJECT_NAME=myapp
```

`arcave init` writes `.arcave/config.yaml`, with every setting at its default. The variable tells arcave which compose project to save: the `name:` of the compose file, as `docker compose ls` lists it.

## 4. Take a savepoint

```shell title="arcave"
arcave savepoint create before-migration
```

```text title="stdout"
Savepoint before-migration · 01a251f8-3016-7b3e-9be2-8497675d6c95 · 21:25:49 · stored 174 MB
            count     size   stored
  volumes       1  49.0 MB   3.4 MB
  layers        1   165 MB  16.8 KB
  images        1   686 MB   171 MB

  roll back:  arcave -p myapp rollback before-migration
```

arcave stopped PostgreSQL, saved the whole project, and started it again. The whole project is the data volume, the image the service runs on, and the files the container changed on its own filesystem. You chose none of that: with no settings, a savepoint holds everything.

## 5. Break something

```shell title="A migration goes wrong"
docker compose exec postgres psql -U postgres demo -c 'drop table notes'
```

## 6. Roll back

```shell title="arcave"
arcave rollback before-migration
```

```text title="stdout"
Rolled back to before-migration · 01a251f8-3016-7b3e-9be2-8497675d6c95 · 2026-12-07 21:25:49
  volumes   1
  layers    1
  safety    taken

Warnings (1)
  ! the containers run on the savepoint's writable layers
    → `docker compose up` of your compose file recreates them on its images and drops those layers

  undo it:  arcave -p myapp rollback 01a251f8-59e4-73e0-9846-2db2cca62649
```

Ask the database:

```shell title="Docker Compose"
docker compose exec postgres psql -U postgres demo -c 'select * from notes'
```

```text title="stdout"
 id |  text
----+--------
  1 | note 1
  2 | note 2
  3 | note 3
  4 | note 4
  5 | note 5
(5 rows)
```

The table is back, and so is everything else the project held when the savepoint was taken.

Two lines of the output are worth a look:

* **`safety taken`** — before it overwrote anything, arcave saved the state you were throwing away. `undo it` names that savepoint: roll back to it and the rollback is undone.
* **The warning** — the container now runs on its saved filesystem. If you run `docker compose up` and it recreates the container, the data volume stays as restored, and only those container files are lost.

That is the whole cycle: save, change anything, roll back. You can roll back to the same savepoint as many times as you need.

## 7. Clean up

```shell
arcave down
rm -rf .arcave
```

```text title="stdout"
Took down myapp
  deployed  before-migration (01a251f8-3016-7b3e-9be2-8497675d6c95) · session baseline
  dropped   1 container, 1 volume, 1 network
  layers    1 tag removed
```

[`arcave down`](reference/cli/down.md) removes the project from Docker: its container, its volume, its network, and the image tag the rollback made for the restored container. The savepoints are in `.arcave/storage`, so removing `.arcave` removes them.

## On your own project

The steps are the same, and your compose file does not have to change:

```shell title="In your project's directory, with the project running"
arcave init
export ARCAVE_COMPOSE_PROJECT_NAME=<the name from `docker compose ls`>
arcave savepoint create <name>
arcave rollback <name>
```

Every service, every volume and every image of the project is saved. Add `.arcave/` to your `.gitignore`.

When the default is not what you want, you say so with `arcave.*` labels in the compose file. The project above, with three of them:

```yaml title="compose.yaml"
services:
  postgres:
    image: postgres:16
    labels:
      arcave.capture.mode: pause               # freeze the database for the capture instead of restarting it
      arcave.hook.pre-capture: sh -c 'psql -U postgres -d "$$POSTGRES_DB" -c CHECKPOINT'
      arcave.image.capture: "false"            # postgres:16 can be pulled again, keep it out of the store
```

Run `docker compose up -d` after changing labels: arcave reads them from the running containers, not from the file. A savepoint of this project then stores 3.4 MB instead of 174 MB, and says what it left out:

```text title="stdout"
Savepoint tuned · 01a251f8-902d-702e-9a36-f6777d06221f · 21:26:14 · stored 3.4 MB
            count     size   stored
  volumes       1  48.9 MB   3.3 MB
  layers        1   165 MB  17.1 KB

Warnings (1)
  ! postgres: image postgres:16 left out by arcave.image.capture=false on service postgres

  roll back:  arcave -p myapp rollback tuned
```

| You want to | Use | Read |
|---|---|---|
| Save a service without restarting it | `arcave.capture.mode` | [Capture modes](providers/compose/capture_modes.md) |
| Run a command in a service before or after a savepoint — a checkpoint, a maintenance switch | `arcave.hook.pre-capture`, `arcave.hook.post-capture` | [Hooks](providers/compose/hooks.md) |
| Leave out a cache, an image, a whole service | `arcave.mounts.exclude`, `arcave.image.capture`, `arcave.capture` | [Capture labels](providers/compose/capture_labels.md) |
| Store only what changed in a large volume | `arcave.backend: cdc` | [Backends](providers/compose/backends.md) |
| Keep savepoints in S3, Azure Blob or on an SFTP server | `storage` in `.arcave/config.yaml` | [Configuration](reference/configuration.md#storage) |

## What to read next

* **[Use cases](use_cases/index.md)** — full walkthroughs: [testing a migration](use_cases/migration_testing.md), [prod-like data](use_cases/prod_like_data.md), a [session per git branch](use_cases/session_per_branch.md).
* **[Sessions](concepts/sessions.md)** — independent lines of savepoints in one project, and branching off one.
* **[`arcave up`](reference/cli/up.md)** — after `arcave down`, build the environment again from any savepoint.
* **[`arcave status`](reference/cli/status.md), [`savepoint list`](reference/cli/savepoint_list.md), [`savepoint remove`](reference/cli/savepoint_remove.md), [`arcave gc`](reference/cli/gc.md)** — see what you have and free the space.
* **[Limitations](reference/limitations.md)** — read this before you build a workflow on arcave.
