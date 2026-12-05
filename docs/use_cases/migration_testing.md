---
title: Testing destructive migrations
description: Run a schema migration against real data, roll the environment back with one command, and run it again — on MySQL with golang-migrate, a migration that stops halfway, with the output of every command.
keywords: [mysql, golang-migrate, schema migration, migration testing, dirty database, savepoint, rollback, docker compose]
---

# Testing destructive migrations

A migration that passes on an empty schema fails on real data, halfway, and leaves the database between two
versions. A savepoint taken before the migration makes going back one command: roll back, fix the migration, run it
again.

![arcave saves the database. You or your agent run the migration; it fails and leaves the database broken halfway. arcave rolls it back, so you can try as many times as it takes: you fix the migration and run it again. Without arcave, a database broken halfway is repaired by hand or reloaded from a dump.](../assets/migration-halfway-on-light.svg)

## Prerequisites

* Docker 25+ with Compose — [Desktop](https://docs.docker.com/desktop/) or
  [Engine](https://docs.docker.com/engine/install/). MySQL and the migration tool run in containers.
* [arcave](../installation.md).

The example is [`examples/migration-testing`](https://github.com/GreenmaskIO/arcave/tree/main/examples/migration-testing) in the arcave
repository: MySQL 8.4 with the [Sakila sample database](https://dev.mysql.com/doc/sakila/en/), and
[golang-migrate](https://github.com/golang-migrate/migrate) as the compose service `migrate`.

```shell
git clone https://github.com/GreenmaskIO/arcave
cd arcave/examples/migration-testing
```

## 1. Start the environment

```shell title="Docker Compose"
docker network create sakila
docker compose up -d --wait
```

The compose file expects the network `sakila` to exist. `--wait` returns once Sakila is loaded.

## 2. Take a savepoint

```shell title="arcave"
export ARCAVE_COMPOSE_PROJECT_NAME=sakila
arcave init
arcave savepoint create before-migration
```

```text title="stdout"
Savepoint before-migration · 01a241b1-d15c-7845-a03c-d135abdbcf32 · 17:35:03 · stored 9.1 MB
            count    size  stored
  volumes       1  232 MB  9.1 MB

Warnings (2)
  ! mysql-1: writable layer left out by arcave.writable-layer.capture=false on service mysql, a rollback creates it fresh from its image
  ! mysql: image sakila-mysql:8.4 left out by arcave.image.capture=false on service mysql

  roll back:  arcave -p sakila rollback before-migration
```

`arcave init` writes `.arcave/config.yaml`; the variable names the compose project to save. The savepoint holds the
database volume, which is all the state MySQL has; the warnings name what `compose.yaml` tells arcave to leave out.

## 3. Run the migration

```sql title="migrations/000001_rental_days.up.sql"
-- How long each rental was out.
ALTER TABLE rental ADD COLUMN days_out INT;
UPDATE rental SET days_out = DATEDIFF(return_date, rental_date);
ALTER TABLE rental MODIFY days_out INT NOT NULL;
```

```shell title="migrate"
docker compose run --rm --quiet migrate up
```

```text title="stderr"
error: migration failed in line 0: -- How long each rental was out.
ALTER TABLE rental ADD COLUMN days_out INT;
UPDATE rental SET days_out = DATEDIFF(return_date, rental_date);
ALTER TABLE rental MODIFY days_out INT NOT NULL;
 (details: Error 1138: Invalid use of NULL value)
```

The last statement failed: some rentals were never returned.

```shell title="MySQL"
docker compose exec -e MYSQL_PWD=sakila mysql mysql sakila -e 'select count(*) from rental where return_date is null'
```

```text title="stdout"
+----------+
| count(*) |
+----------+
|      183 |
+----------+
```

Those 183 rows have no `days_out`, so the column cannot become `NOT NULL`. MySQL does not undo the statements that
passed: the column is added and filled.

## 4. Run it again

```shell title="migrate"
docker compose run --rm --quiet migrate up
```

```text title="stderr"
error: Dirty database version 1. Fix and force version.
```

The database is neither before the migration nor after it, and golang-migrate goes no further until it is repaired
by hand.

## 5. Roll back

```shell title="arcave"
arcave rollback before-migration
```

```text title="stdout"
Rolled back to before-migration · 01a241b1-d15c-7845-a03c-d135abdbcf32 · 2026-12-04 17:35:03
  volumes   1
  safety    taken

  undo it:  arcave -p sakila rollback 01a241b1-f029-76c6-867d-18a2ee026768
```

The database is as it was in step 2: schema, data, and the version table golang-migrate keeps in it. The broken
state is kept too, as a [safety snapshot](../concepts/rollback.md#safety-snapshot) the `undo it` line returns to.

## 6. Fix the migration and run it

A rental that was not returned has no days out, so the column stays nullable. Delete the last statement:

```sql title="migrations/000001_rental_days.up.sql"
-- How long each rental was out.
ALTER TABLE rental ADD COLUMN days_out INT;
UPDATE rental SET days_out = DATEDIFF(return_date, rental_date);
```

```shell title="migrate"
docker compose run --rm --quiet migrate up
```

```text title="stderr"
1/u rental_days (205.63325ms)
```

The same command that answered `Dirty database` now applies the migration. If the fix is wrong too, roll back and
run again: every attempt starts from the same state.

:::tip[The same loop for an agent]
An agent works the same way, only more often: it runs the migration, reads the error, changes the file and runs it
again. With a savepoint behind it, a wrong attempt costs one rollback instead of a database to repair, and
[`arcave mcp`](../reference/cli/mcp.md) gives the agent the savepoint and the rollback as tools of its own.
:::

## In CI

With stdout a pipe, arcave prints its result as JSON:

```shell
SP=$(arcave savepoint create "ci-${GITHUB_RUN_ID}" | jq -r .id)
docker compose run --rm migrate up || { arcave rollback "$SP"; exit 1; }
```

A savepoint's name is unique in its session; the run id keeps it so.

## Clean up

```shell
git restore migrations
```

```shell title="arcave"
arcave down
arcave session remove --force baseline
```

```text title="stdout"
Took down sakila
  deployed  before-migration (01a241b1-d15c-7845-a03c-d135abdbcf32) · session baseline
  dropped   1 container, 1 volume
Removed session 00000000-0000-0000-0000-000000000001 · freed 19.0 MB
```

```shell title="Docker Compose"
docker network rm sakila
```

`arcave down` removes the environment with its volume; `session remove --force baseline` deletes the savepoints.
The image `sakila-mysql:8.4` stays.
