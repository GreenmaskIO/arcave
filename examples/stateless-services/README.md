# arcave with the services outside the environment

arcave saves and rolls back the environment — PostgreSQL and Kafka — while the services that use it are built and
run beside it, revision by revision, by `docker compose` alone. Two compose projects, one network. The walkthrough
with the output of every step: [Rolling back data, not code](https://github.com/GreenmaskIO/arcave/blob/main/docs/use_cases/stateless_services.md).

| What | Where |
|---|---|
| The environment arcave saves | `env/` (`orders-env`): `postgres` (volume `pgdata`), `kafka` (one KRaft node, volume `kafkadata`) |
| The services | `app/` (`orders-app`): `api` on `127.0.0.1:58080`, `worker`; arcave does not save them |
| Revisions | `app/v1`, `app/v2`: one Go program each, migrations built into the image; `REV` picks one, `v1` by default |
| The tool | service `orders` in `app/`, a tool `up` leaves out: `orders migrate`, `orders seed`, `orders stats` |
| The network | `orders`, created by hand, `external` in both compose files: neither project owns it |
| Savepoints | `env/.arcave/storage` |

Every order is a row in `orders` and an event in the topic `orders`; `worker` folds the events into
`customer_totals` and keeps its position in `worker_progress`, in the same transaction; when the topic no longer has
the offset it was reading, it resumes after that position. `api` writes the row, then
the event, with no outbox: a simplification of the example. v2 moves amounts from cents to `numeric` with a
currency; its migration `002_amount_currency.sql` divides by `100`, an integer, and drops the cents.

The network is created by hand and external in both projects, so a rollback of `env` leaves it and the services on
it alone.

Needs Docker 25+ and arcave.

```shell
docker network create orders
```

## Start v1

From `examples/stateless-services`:

```shell
cd env
docker compose up -d --wait
cd ../app
alias orders='docker compose run --rm --quiet orders'
orders migrate
docker compose up -d --wait
orders seed                 # 10,000 orders for 200 customers, then waits for the worker
```

The state, read before and after every step below — the total of one customer through `api`, then the orders in
PostgreSQL, the end of the topic and the worker's lag:

```shell
curl -s 127.0.0.1:58080/customers/42/total
orders stats
```

## Save the environment

In `env/`:

```shell
export ARCAVE_COMPOSE_PROJECT_NAME=orders-env
arcave init
arcave savepoint create before-v2
```

The savepoint holds PostgreSQL and Kafka only: nothing of `orders-app`. Take one while no orders come in: the two
stores are held still one after the other, and with no outbox an order placed in between is saved as a row without
its event.

## v2 breaks the totals

In `app/`:

```shell
export REV=v2
docker compose up -d --build --wait
orders migrate
for a in 12.50 7.99 100.01; do
  curl -s -XPOST 127.0.0.1:58080/orders \
    -d "{\"customer_id\":42,\"amount\":\"$a\",\"currency\":\"EUR\"}"
done
curl -s 127.0.0.1:58080/customers/42/total     # 22426.50, not 22426.77: the cents are gone
```

Back to v1 does not help: the schema is v2's now, and so are the last events of the topic.

```shell
export REV=v1
docker compose up -d --wait
curl -s 127.0.0.1:58080/customers/42/total     # column "total_cents" does not exist
```

## Roll the environment back

In `env/`:

```shell
arcave rollback before-v2
```

The state is that of `before-v2` again. `api` and `worker` need no restart: they reconnect on their own, and the
worker resumes after its position in PostgreSQL.

## The fixed v2

In `app/`:

```shell
perl -pi -e 's{/ 100\b}{/ 100.0}' v2/migrations/002_amount_currency.sql
export REV=v2
docker compose up -d --build --wait
orders migrate
```

Placed again, the same three orders keep every cent: 22426.77.

## Clean up

```shell
docker compose down                            # in app/
git restore v2/migrations/002_amount_currency.sql
cd ../env
arcave down
arcave session remove --force baseline
docker network rm orders
```
