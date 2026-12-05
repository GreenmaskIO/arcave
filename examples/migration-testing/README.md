# Testing migrations with arcave

A MySQL database with real data, a migration tool beside it, and a migration that passes on an empty schema and
stops halfway on the data. arcave saves the environment before the attempt and rolls it back after, so every
attempt starts from the same state. The walkthrough, with the output of every step: [Testing destructive
migrations](https://github.com/GreenmaskIO/arcave/blob/main/docs/use_cases/migration_testing.md).

| What | Where |
|---|---|
| The environment arcave saves | compose project `sakila`: `mysql`, MySQL 8.4 with the [Sakila sample database](https://dev.mysql.com/doc/sakila/en/) on the volume `mysqldata` |
| The image | `sakila-mysql:8.4`, built from `mysql/`: Sakila is downloaded at build time and loaded on the first start |
| The tool | service `migrate` ([golang-migrate](https://github.com/golang-migrate/migrate)), run on demand: `docker compose run --rm migrate up` |
| The migration | `migrations/000001_rental_days`, an `up` and a `down` |
| The network | `sakila`, created by hand, `external` in the compose file |
| Savepoints | `.arcave/storage` |

`000001_rental_days.up.sql` adds `rental.days_out`, fills it and makes it `NOT NULL`; 183 rentals were never
returned, so the last statement fails. MySQL does not undo the statements that passed: the column stays, and
golang-migrate marks the database dirty.

Needs Docker 25+ and arcave.

## Run

From `examples/migration-testing`:

```shell
docker network create sakila
docker compose up -d --wait

export ARCAVE_COMPOSE_PROJECT_NAME=sakila
arcave init
arcave savepoint create before-migration

docker compose run --rm --quiet migrate up      # Error 1138: Invalid use of NULL value
docker compose run --rm --quiet migrate up      # error: Dirty database version 1. Fix and force version.

arcave rollback before-migration
```

Delete the last statement of `migrations/000001_rental_days.up.sql`, the one with `NOT NULL`, and run it again:

```shell
docker compose run --rm --quiet migrate up      # 1/u rental_days
```

## Clean up

```shell
arcave down
arcave session remove --force baseline
docker network rm sakila
git restore migrations
```
