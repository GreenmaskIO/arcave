---
title: A session per git branch
description: Keep the state of a Docker Compose environment per git branch — a session for each feature branch, forked from a shared baseline, so a checkout brings back the database that branch's migrations ran on. Step by step on MySQL with golang-migrate, with the output of every command.
keywords: [git branch, feature branch, database branching, environment branching, session, fork, schema migration, golang-migrate, mysql, savepoint, rollback, docker compose, local development]
---

# A session per git branch

`git checkout` changes the code and leaves the database where the other branch put it. The migrations of the branch
you left are still applied, the ones of the branch you came to are not, and the migration tool either refuses or,
worse, reports that there is nothing to do. The usual way out is to drop the database and seed it again, on every
switch.

Give each git branch a [session](../concepts/sessions.md): its own line of savepoints, forked from a shared baseline.
Before you leave a branch you save the environment into its session, and when you come back, one rollback returns it
as you left it: schema, data, and the version the migration tool recorded.

One environment runs the whole time. A session is stored state, not a second database beside the first, and a switch
is a savepoint and a rollback: seconds here, not an instant.
[How this differs from database branching](#how-this-differs-from-database-branching) says where that matters.

![Without arcave: on branch A the code and the database match; you check out branch B, the code is branch B and the database is still the one for branch A, so migrations fail or report no change, and you drop the database and seed it again. With arcave: arcave saves the database into session A, you check out branch B, and arcave rolls the database back to session B, so the code and the database match again. arcave keeps a saved database per branch: back on branch A, its database returns as you left it.](../assets/session-per-branch-on-light.svg)

On this page you take two feature branches, each with a migration of its own, run the first, switch to the second and
see the database not follow, give the second branch its own state, and come back to the first. Then a git hook does
the switching for you.

## Prerequisites

* Docker 25+ with Compose — [Desktop](https://docs.docker.com/desktop/) or
  [Engine](https://docs.docker.com/engine/install/). MySQL and the migration tool run in containers.
* [arcave](../installation.md), on `PATH`.
* `make` and `git`.

The example is
[`examples/session-per-branch`](https://github.com/GreenmaskIO/arcave/tree/main/examples/session-per-branch) in the
arcave repository:

```shell
git clone https://github.com/GreenmaskIO/arcave
cd arcave/examples/session-per-branch
make setup
cd ~/rental
```

`make setup` creates a git repository of your own in `~/rental`, so its branches stay out of arcave's, and starts the
environment; `make setup WORKSPACE=<dir>` puts it somewhere else. Every command below runs in `~/rental`.

| What | Where |
|---|---|
| The environment | compose project `rental`: MySQL 8.4 with the [Sakila sample database](https://dev.mysql.com/doc/sakila/en/) on the volume `mysqldata` |
| The migration tool | [golang-migrate](https://github.com/golang-migrate/migrate), the compose service `migrate`; it reads `migrations/` of the branch you are on |
| `main` | no migration |
| `feature/rental-days` | `000001_rental_days`: adds `rental.days_out` |
| `feature/customer-tier` | `000001_customer_tier`: adds `customer.tier` |
| Savepoints | `.arcave/storage`, ignored by git |

Both branches started from `main`, so both number their migration `000001`.

## Part 1. Save the state every branch starts from

```shell title="arcave"
export ARCAVE_COMPOSE_PROJECT_NAME=rental
arcave init
arcave savepoint create main
```

```text title="stdout"
Savepoint main · 01a24770-07ee-7b85-9a06-8f82ba0beca5 · 20:20:55 · stored 9.1 MB
            count    size  stored
  volumes       1  232 MB  9.1 MB

Warnings (2)
  ! mysql-1: writable layer left out by arcave.writable-layer.capture=false on service mysql, a rollback creates it fresh from its image
  ! mysql: image sakila-mysql:8.4 left out by arcave.image.capture=false on service mysql

  roll back:  arcave -p rental rollback main
```

`arcave init` writes `.arcave/config.yaml`; the variable names the compose project to save. The savepoint is the
database as `main` has it, with no migration applied, and it is in `baseline`, the session every command works in
until you choose another; this first savepoint creates it. The warnings name what `compose.yaml` tells arcave to leave out: the state is the volume.

## Part 2. Work on the first branch

### 2.1 Give the branch a session

```shell title="git"
git checkout feature/rental-days
```

```shell title="arcave"
arcave session create --name feature/rental-days --from baseline
arcave session set feature/rental-days
```

```text title="stdout"
Session feature/rental-days · 01a24770-1d76-7e30-8723-40036a6e3391 · from 01a24770-0791-7c2e-9d41-6b8a3f5e2c17
Session feature/rental-days · 01a24770-1d76-7e30-8723-40036a6e3391 · from 01a24770-0791-7c2e-9d41-6b8a3f5e2c17
```

`session create --from baseline` copies `baseline` with its savepoint `main` into a session named like the branch;
it took a second. `session set` makes that session the current one: the commands that follow work in it. The running
database is not touched by either.

### 2.2 Run the branch's migration

```shell title="migrate"
docker compose run --rm --quiet migrate up
```

```text title="stderr"
1/u rental_days (237.503ms)
```

```shell title="MySQL"
docker compose exec -e MYSQL_PWD=sakila mysql mysql -t sakila \
  -e 'select rental_id, rental_date, return_date, days_out from rental limit 3'
```

```text title="stdout"
+-----------+---------------------+---------------------+----------+
| rental_id | rental_date         | return_date         | days_out |
+-----------+---------------------+---------------------+----------+
|         1 | 2005-05-24 22:53:30 | 2005-05-26 22:04:30 |        2 |
|         2 | 2005-05-24 22:54:33 | 2005-05-28 19:40:33 |        4 |
|         3 | 2005-05-24 23:03:39 | 2005-06-01 22:12:39 |        8 |
+-----------+---------------------+---------------------+----------+
```

The database is now at version 1 of this branch: `rental` has `days_out`.

## Part 3. Switch to the second branch

### 3.1 Save before you leave

```shell title="arcave"
arcave savepoint create days-out
```

```text title="stdout (trimmed)"
Savepoint days-out · 01a24770-286c-76ca-b97a-ad8932292dca · 20:21:03 · stored 10.1 MB
            count    size   stored
  volumes       1  234 MB  10.1 MB
```

The savepoint goes into the current session, `feature/rental-days`. It took 6 seconds, the database stopped for them.

### 3.2 See the database not follow

```shell title="git"
git checkout feature/customer-tier
```

```shell title="migrate"
docker compose run --rm --quiet migrate up
docker compose run --rm --quiet migrate version
```

```text title="output"
no change
1
```

`migrations/` now holds `000001_customer_tier` and nothing else, and the database says it is at version 1: the one
the other branch applied. golang-migrate finds nothing to do. `customer` has no `tier`, `rental` still has the other
branch's `days_out`, and no command has failed.

### 3.3 Give this branch its own state

```shell title="arcave"
arcave session create --name feature/customer-tier --from baseline
arcave session set feature/customer-tier
arcave rollback main
```

```text title="stdout"
Session feature/customer-tier · 01a24770-5ed8-7c19-bc85-15872dba6b78 · from 01a24770-0791-7c2e-9d41-6b8a3f5e2c17
Session feature/customer-tier · 01a24770-5ed8-7c19-bc85-15872dba6b78 · from 01a24770-0791-7c2e-9d41-6b8a3f5e2c17
Rolled back to main · 01a24770-07ee-7b85-9a06-8f82ba0beca5 · 2026-12-05 20:20:55
  volumes   1
  safety    taken

  undo it:  arcave -p rental rollback 01a24770-6721-73b5-b943-9fd4480758f3
```

A fork deploys nothing, so the rollback is what puts this session's `main` into the running database; it took 9
seconds. Now the migration has something to do:

```shell title="migrate"
docker compose run --rm --quiet migrate up
```

```text title="stderr"
1/u customer_tier (55.781876ms)
```

```shell title="MySQL"
docker compose exec -e MYSQL_PWD=sakila mysql mysql -t sakila \
  -e 'select tier, count(*) from customer group by tier order by 2 desc'
```

```text title="stdout"
+--------+----------+
| tier   | count(*) |
+--------+----------+
| silver |      349 |
| basic  |      204 |
| gold   |       46 |
+--------+----------+
```

`customer` has its `tier`, and `days_out` is gone from `rental`: this database never saw the other branch.

## Part 4. Come back to the first branch

Save, check out, name the session, roll back to its newest savepoint:

```shell title="arcave, git"
arcave savepoint create tier
git checkout feature/rental-days
arcave session set feature/rental-days
arcave rollback latest
```

```text title="stdout (trimmed)"
Savepoint tier · 01a24770-8cc5-796a-a5ac-e0c56d443233 · 20:21:29 · stored 9.0 MB
Session feature/rental-days · 01a24770-1d76-7e30-8723-40036a6e3391 · from 01a24770-0791-7c2e-9d41-6b8a3f5e2c17
Rolled back to days-out · 01a24770-286c-76ca-b97a-ad8932292dca · 2026-12-05 20:21:03
  volumes   1
  safety    taken

  undo it:  arcave -p rental rollback 01a24770-a5aa-702a-ac0d-e360941caf59
```

`latest` is the newest savepoint of the session the command works in: `days-out` here, `tier` in the other.

```shell title="migrate"
docker compose run --rm --quiet migrate up
```

```text title="stderr"
no change
```

```shell title="MySQL"
docker compose exec -e MYSQL_PWD=sakila mysql mysql -t sakila \
  -e 'select rental_id, rental_date, return_date, days_out from rental limit 3'
```

```text title="stdout"
+-----------+---------------------+---------------------+----------+
| rental_id | rental_date         | return_date         | days_out |
+-----------+---------------------+---------------------+----------+
|         1 | 2005-05-24 22:53:30 | 2005-05-26 22:04:30 |        2 |
|         2 | 2005-05-24 22:54:33 | 2005-05-28 19:40:33 |        4 |
|         3 | 2005-05-24 23:03:39 | 2005-06-01 22:12:39 |        8 |
+-----------+---------------------+---------------------+----------+
```

This time `no change` is true: the database is the one this branch left, `days_out` filled and `tier` absent.

```shell title="arcave"
arcave session list
arcave savepoint list --include-safety-snapshots
```

```text title="stdout"
  NAME                   ID                                    CREATED           SAVEPOINTS     SIZE     COMPOSE PROJECTS
  feature/customer-tier  01a24770-5ed8-7c19-bc85-15872dba6b78  2026-12-05 20:21  2 (+1 safety)  27.1 MB  rental
* feature/rental-days    01a24770-1d76-7e30-8723-40036a6e3391  2026-12-05 20:20  2 (+1 safety)  28.3 MB  rental
  baseline               01a24770-0791-7c2e-9d41-6b8a3f5e2c17  2026-12-05 20:20  1              9.1 MB   rental

NAME                                  ID                                    CREATED           VOLUMES  LAYERS  STORED   NOT COVERED
before rollback to days-out (safety)  01a24770-a5aa-702a-ac0d-e360941caf59  2026-12-05 20:21  1        0       9.1 MB   2
days-out                              01a24770-286c-76ca-b97a-ad8932292dca  2026-12-05 20:21  1        0       10.1 MB  2
main                                  01a24770-07ee-7b85-9a06-8f82ba0beca5  2026-12-05 20:20  1        0       9.1 MB  2
```

Each session holds its copy of `main` and what was saved in it; `tier` is in the other session and not in this list.
The [safety snapshot](../concepts/rollback.md#safety-snapshot) is the state the rollback replaced, and a rollback
records it in the session it runs in: this one holds the other branch's database, the same state `tier` holds there.

## Part 5. Let git do it

The three steps of a switch are always the same, so a `post-checkout` hook can run them. The repository has one,
[`post-checkout`](https://github.com/GreenmaskIO/arcave/blob/main/examples/session-per-branch/workspace/post-checkout):

```shell title=".git/hooks/post-checkout (the part that acts)"
arcave savepoint create "left-$(date +%Y%m%d-%H%M%S)"   # into the session being left
arcave session set "$branch"
arcave rollback latest --no-safety-snapshot             # the savepoint above is the way back
```

Before that it checks that the checkout changed the branch, and that a session named like the branch exists and is
not the current one already; otherwise it does nothing. Git does not carry hooks with a repository, so install it:

```shell title="git"
cp post-checkout .git/hooks/post-checkout
git checkout feature/customer-tier
```

```text title="stdout (trimmed)"
Savepoint left-20261205-202154 · 01a24770-f6fd-7720-90b6-74e14411e55c · 20:21:54 · …
Session feature/customer-tier · 01a24770-5ed8-7c19-bc85-15872dba6b78 · from 01a24770-0791-7c2e-9d41-6b8a3f5e2c17
Rolled back to tier · 01a24770-8cc5-796a-a5ac-e0c56d443233 · 2026-12-05 20:21:29
  volumes   1
  safety    none
```

The checkout took 16 seconds and the database is the second branch's again, `tier` and all. The rollback takes no
safety snapshot, because the hook saved the same state a moment before. A branch without a session — `main` here —
changes nothing: the environment stays as the last branch left it. A new branch gets its session by hand, as in
[step 3.3](#33-give-this-branch-its-own-state).

## What a switch costs

Measured on this example, a 232 MB volume on a laptop:

| Step | Time | Stored |
|---|---|---|
| `session create --from baseline` | 1 s | a copy of `baseline`, 9.1 MB |
| `savepoint create` | 6 s | 9–10 MB |
| `rollback` | 9–10 s | 9 MB for its safety snapshot |
| A checkout with the hook | 16 s | one savepoint |

The database is stopped for the savepoint and for the rollback. Every switch leaves a savepoint behind, and a
session's size grows with them: prune inside a session with `arcave savepoint remove --retain-recent 3` and
`arcave gc`, see [Pruning savepoints](../concepts/pruning_savepoints.md). The times grow with the data; the
[`cdc` backend](../providers/compose/backends.md) keeps what each savepoint stores down to what changed.

## Doing this in your project

1. **Keep in the compose project arcave saves only what holds state.** A rollback returns everything a savepoint
   holds, and by default that includes the images and the containers' writable layers: a service built from the
   branch would come back as the build of the day the savepoint was taken, not as your checkout. Put the services you
   build in a compose project of their own — see [Rolling back data, not code](stateless_services.md) — or leave their
   images out with [capture labels](../providers/compose/capture_labels.md) and rebuild after a switch.
2. **Name the session after the branch.** arcave does not read your repository: the name is the only tie, and it is
   what the hook goes by.
3. **Save before you leave.** What was not saved is not in the session. A rollback without the hook still keeps it as
   a safety snapshot, in the session you switched to, until `arcave gc` retires it.
4. **Keep `baseline` small.** A fork copies the session it starts from, every savepoint of it. One savepoint of
   `main`'s state is enough to start a branch from.
5. **Move `baseline` forward when `main` moves.** After a merge, apply `main`'s migrations on `baseline`'s state and
   save it again. Nothing merges or rebases data: a session forked earlier keeps the `main` it started from, and a
   branch rebased onto the new `main` starts a new session.
6. **Remove the session with the branch**:

   ```shell title="arcave"
   arcave session remove feature/customer-tier
   ```

   ```text title="stdout"
   Removed session 01a24770-5ed8-7c19-bc85-15872dba6b78 · freed 36.1 MB
   ```

   The current session is refused without `--force`; set another first.

## How this differs from database branching

A session per branch gives a laptop most of what database branching is used for in development, by another
mechanism:

* **One environment runs.** A session is stored, not deployed: two branches are never live and queryable at once.
* **A switch is downtime.** A savepoint and a rollback stop the compose project, seconds to minutes with the size of
  the data, where a copy-on-write branch is instant.
* **A fork is a copy.** Sessions share no data, so a fork costs the size of the session it copies.
* **Only what you saved.** There is no point-in-time recovery, no diff between two sessions and no merge.
* **The whole compose project.** A rollback returns every volume the savepoint holds, not one database of several.

If you need several environments live at once or instant switching, that is a database with branching, or an
environment per branch. A session per branch is for the compose project you already run, with nothing but Docker.

## Clean up

```shell title="examples/session-per-branch/"
make clean
```

It runs `arcave -p rental down --force` in `~/rental` and deletes `~/rental` with its
savepoints. The image `sakila-mysql:8.4` stays.

## Related docs

* [Sessions](../concepts/sessions.md) — what a session is, and how a fork relates to a rollback.
* [arcave session](../reference/cli/session.md) — the commands, their flags and their output.
* [Testing destructive migrations](migration_testing.md) — the same database, and a migration that stops halfway.
* [Rolling back data, not code](stateless_services.md) — the services you build, kept out of the savepoints.
* [Limitations](../reference/limitations.md) — the constraints above, stated once for the whole tool.
