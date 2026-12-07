# Getting started with arcave

The smallest environment worth saving: one PostgreSQL with its data in a named volume, as compose project `myapp`.
Take a savepoint, drop a table, roll back. The walkthrough, with the output of every step: [Getting
started](https://github.com/GreenmaskIO/arcave/blob/main/docs/getting_started.md).

```shell
docker compose up -d --wait
docker compose exec postgres psql -U postgres demo -c \
  "create table notes as select g as id, 'note ' || g as text from generate_series(1, 5) g"

arcave init
export ARCAVE_COMPOSE_PROJECT_NAME=myapp
arcave savepoint create before-migration

docker compose exec postgres psql -U postgres demo -c 'drop table notes'
arcave rollback before-migration
docker compose exec postgres psql -U postgres demo -c 'select * from notes'
```

Clean up:

```shell
arcave down
rm -rf .arcave
```
