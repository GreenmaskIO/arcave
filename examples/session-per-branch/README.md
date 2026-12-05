# A session per git branch

Two feature branches, each with a migration of its own, and one MySQL they both run against. `git checkout` changes
the migrations and leaves the database where the other branch put it; an arcave session per branch keeps each
branch's database, and a rollback brings it back on the way in. The walkthrough, with the output of every step:
[A session per git branch](https://github.com/GreenmaskIO/arcave/blob/main/docs/use_cases/session_per_branch.md).

| What | Where |
|---|---|
| The repository | a directory of yours, `~/rental` unless `WORKSPACE` says otherwise, with its own git: `main`, `feature/rental-days`, `feature/customer-tier` |
| The environment arcave saves | compose project `rental`: `mysql`, MySQL 8.4 with the [Sakila sample database](https://dev.mysql.com/doc/sakila/en/) on the volume `mysqldata` |
| The image | `sakila-mysql:8.4`, built by `setup.sh` from `../migration-testing/mysql` |
| The tool | service `migrate` ([golang-migrate](https://github.com/golang-migrate/migrate)), run on demand: `docker compose run --rm migrate up` |
| The migrations | `branches/rental-days` and `branches/customer-tier`, each committed to its branch as `migrations/000001_…` |
| The hook | `workspace/post-checkout`: saves the session being left, rolls back to the newest savepoint of the branch's session |
| Savepoints | `.arcave/storage` in the repository, ignored by git |

Needs Docker 25+, `make`, `git` and arcave on `PATH`.

## Run

```shell
make setup                                   # the repository, the image, the environment
cd ~/rental

export ARCAVE_COMPOSE_PROJECT_NAME=rental
arcave init
arcave savepoint create main                 # the state every branch starts from, in baseline

git checkout feature/rental-days
arcave session create --name feature/rental-days --from baseline
arcave session set feature/rental-days
docker compose run --rm --quiet migrate up   # 1/u rental_days
arcave savepoint create days-out             # save before you leave

git checkout feature/customer-tier
docker compose run --rm --quiet migrate up   # no change: the database is still the other branch's
arcave session create --name feature/customer-tier --from baseline
arcave session set feature/customer-tier
arcave rollback main                         # this session's copy of main
docker compose run --rm --quiet migrate up   # 1/u customer_tier
arcave savepoint create tier

git checkout feature/rental-days
arcave session set feature/rental-days
arcave rollback latest                       # days-out: the database as this branch left it
```

With the hook, a checkout does the last three by itself:

```shell
cp post-checkout .git/hooks/post-checkout
git checkout feature/customer-tier
```

## Clean up

From `examples/session-per-branch`:

```shell
make clean
```
