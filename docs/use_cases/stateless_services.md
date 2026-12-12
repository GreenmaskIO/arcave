---
title: Rolling back data, not code
description: Keep PostgreSQL and Kafka in a compose project arcave saves and the services you rebuild in another — a migration that breaks the data is undone with one rollback.
keywords: [stateless services, stateful services, microservices, schema migration, event format, kafka, postgresql, savepoint, rollback, docker compose]
---

# Rolling back data, not code

Going back to the previous revision of a service does not take its data back: the migration has already changed the
schema, and the topic already holds events in the new format. A down migration has to be written and tested, some
migrations cannot be undone, and none of them takes an event out of a topic.

Keep the stateful services — the database, the broker — in a compose project arcave saves, and the services you
rebuild in a compose project beside it. The code goes back with `docker compose`, the state with `arcave rollback`,
and neither touches the other.

![One environment in two compose files. On the left, env/compose.yaml holds the stateful services, postgres and kafka, managed by arcave: savepoint and rollback. On the right, app/compose.yaml holds the stateless services, api and worker, managed by you or your agent: build, run, replace. env/compose.yaml declares the network orders, and app/compose.yaml joins it as external: over it the two sides reach each other.](../assets/stateful-stateless-compose-on-light.svg)

arcave saves and rolls back a compose project as a whole, so the services you rebuild get a project of their own: a
rollback returns the state and leaves your build alone. The two projects meet on a network the environment
declares and the services join as `external`.

## Prerequisites

* Docker 25+ with Compose — [Desktop](https://docs.docker.com/desktop/) or
  [Engine](https://docs.docker.com/engine/install/). Nothing else is installed: the services are built in containers.
* [arcave](../installation.md).

The example is [`examples/stateless-services`](https://github.com/GreenmaskIO/arcave/tree/main/examples/stateless-services) in the arcave
repository:

```shell
git clone https://github.com/GreenmaskIO/arcave
cd arcave/examples/stateless-services
```

| What | Where |
|---|---|
| The environment | `env/`: `postgres` and `kafka`, a volume each |
| The services | `app/`: `api` on `127.0.0.1:58080`, `worker` |
| Revisions | `app/v1`, `app/v2`: one Go program each, its migrations built into the image; `REV` picks one |

Every order is a row in PostgreSQL and an event in the Kafka topic `orders`; `worker` reads the events and adds them
up into a total per customer.

Keep two terminals open, one in `env/` and one in `app/`: the title of each command block says which.

## Part 1. Start the example and save its state

### 1.1 Start the environment

```shell title="env/"
docker compose up -d --wait
```

### 1.2 Start the services

```shell title="app/"
alias orders='docker compose run --rm --quiet orders'
orders migrate
docker compose up -d --wait
orders seed
```

```text title="stderr"
applied 001_init.sql
created topic orders
placed 10000 orders for 200 customers
worker caught up: 10000 events
```

`orders` is the services' own binary run as a tool, at the revision `REV` names — v1 while it is unset. `seed`
returns once `worker` has added up all 10,000 orders.

### 1.3 Read the state

```shell title="app/"
curl -s 127.0.0.1:58080/customers/42/total
orders stats
```

```text title="stdout"
{"customer_id":42,"orders":44,"total_cents":2230627}
postgres  10000 orders, 5045428.79 in all
kafka     10000 events, worker 0 behind
```

Customer 42 has 44 orders for 22,306.27, and all the orders add up to 5,045,428.79. The steps below read these
numbers again.

### 1.4 Take a savepoint

```shell title="env/"
export ARCAVE_COMPOSE_PROJECT_NAME=orders-env
arcave init
arcave savepoint create before-v2
```

```text title="stdout"
Savepoint before-v2 · 01a240d5-bdb1-7562-bc08-2b1b2075d1d5 · 13:34:40 · stored 6.7 MB
            count     size  stored
  volumes       2  67.9 MB  6.7 MB

Warnings (4)
  ! kafka-1: writable layer left out by arcave.writable-layer.capture=false on service kafka, a rollback creates it fresh from its image
  ! postgres-1: writable layer left out by arcave.writable-layer.capture=false on service postgres, a rollback creates it fresh from its image
  ! kafka: image apache/kafka:4.3.1 left out by arcave.image.capture=false on service kafka
  ! postgres: image postgres:19 left out by arcave.image.capture=false on service postgres

  roll back:  arcave -p orders-env rollback before-v2
```

The savepoint holds the two volumes and nothing of `app`. The warnings name what the
[labels](../providers/compose/capture_labels.md) in `env/compose.yaml` leave out on purpose: both images come from
Docker Hub, and neither service keeps anything outside its volume.

The savepoint took 14 seconds. `api` and `worker` stayed up and reconnected to the environment on their own.

## Part 2. Break the data with a new revision

### 2.1 Look at the migration

v2 moves amounts from cents to currency units with a currency beside each, in the tables and in the events:

```sql title="app/v2/migrations/002_amount_currency.sql"
ALTER TABLE orders ADD COLUMN amount numeric(12,2), ADD COLUMN currency text;
UPDATE orders SET amount = amount_cents / 100, currency = 'EUR';
ALTER TABLE orders ALTER COLUMN amount SET NOT NULL, ALTER COLUMN currency SET NOT NULL, DROP COLUMN amount_cents;

ALTER TABLE customer_totals ADD COLUMN total numeric(14,2);
UPDATE customer_totals SET total = total_cents / 100;
ALTER TABLE customer_totals ALTER COLUMN total SET NOT NULL, DROP COLUMN total_cents;
```

### 2.2 Build and run the new revision

```shell title="app/"
export REV=v2
docker compose up -d --build --wait
orders migrate
```

```text title="stderr"
applied 002_amount_currency.sql
```

Compose builds `orders:v2` and replaces `api` and `worker`; the migration runs without an error.

### 2.3 Place orders and read the state

Three orders of customer 42, 120.50 in all:

```shell title="app/"
for a in 12.50 7.99 100.01; do
  curl -s -XPOST 127.0.0.1:58080/orders \
    -d "{\"customer_id\":42,\"amount\":\"$a\",\"currency\":\"EUR\"}"
done
```

```text title="stdout"
{"order_id":10001}
{"order_id":10002}
{"order_id":10003}
```

```shell title="app/"
curl -s 127.0.0.1:58080/customers/42/total
orders stats
```

```text title="stdout"
{"customer_id":42,"orders":47,"total":"22426.50"}
postgres  10003 orders, 5040596.50 in all
kafka     10003 events, worker 0 behind
```

| | Expected | v2 reports |
|---|---|---|
| Customer 42 | 22,306.27 + 120.50 = 22,426.77 | 22,426.50 |
| All orders | 5,045,428.79 + 120.50 = 5,045,549.29 | 5,040,596.50 |

4,952.79 is gone. `amount_cents / 100` divides two integers, so every amount lost its cents before it reached
`numeric`, and the column that held them is dropped.

## Part 3. Bring back the code, then the data

### 3.1 Go back to the old revision

```shell title="app/"
export REV=v1
docker compose up -d --wait
curl -s -w " [%{http_code}]\n" 127.0.0.1:58080/customers/42/total
curl -s -w " [%{http_code}]\n" -XPOST 127.0.0.1:58080/orders \
  -d "{\"customer_id\":42,\"amount_cents\":1250}"
```

```text title="stdout"
ERROR: column "total_cents" does not exist (SQLSTATE 42703)
 [500]
ERROR: column "amount_cents" of relation "orders" does not exist (SQLSTATE 42703)
 [500]
```

v1 is up and its health checks pass, but every request fails: the schema is v2's. So is the end of the topic:

```shell title="env/"
docker compose exec -T kafka /opt/kafka/bin/kafka-console-consumer.sh \
  --bootstrap-server localhost:9092 --topic orders --partition 0 --offset 9999 \
  --max-messages 4 --timeout-ms 15000
```

```text title="stdout"
{"v":1,"order_id":10000,"customer_id":190,"amount_cents":28144}
{"v":2,"order_id":10001,"customer_id":42,"amount":"12.50","currency":"EUR"}
{"v":2,"order_id":10002,"customer_id":42,"amount":"7.99","currency":"EUR"}
{"v":2,"order_id":10003,"customer_id":42,"amount":"100.01","currency":"EUR"}
```

The last event of v1, then three of v2, which v1 does not read.

### 3.2 Roll the environment back

```shell title="env/"
arcave rollback before-v2
```

```text title="stdout"
Rolled back to before-v2 · 01a240d5-bdb1-7562-bc08-2b1b2075d1d5 · 2026-12-04 13:34:40
  volumes   2
  safety    taken

  undo it:  arcave -p orders-env rollback 01a240d6-6e21-70cb-b307-3c3c05a4bc99
```

It took 9 seconds. Before it overwrote anything, the rollback saved the broken state as a safety snapshot; the
`undo it` line returns to it.

### 3.3 Read the state again

```shell title="app/"
curl -s 127.0.0.1:58080/customers/42/total
orders stats
```

```text title="stdout"
{"customer_id":42,"orders":44,"total_cents":2230627}
postgres  10000 orders, 5045428.79 in all
kafka     10000 events, worker 0 behind
```

The numbers of step 1.3: the schema, the rows and the topic are those of `before-v2`, and v1 answers again. Nothing
in `app` was restarted: `api` and `worker` reconnected on their own.

### 3.4 Fix the migration and roll it out

Divide by `100.0` in both statements:

```shell title="app/"
perl -pi -e 's{/ 100\b}{/ 100.0}' v2/migrations/002_amount_currency.sql
grep -n '/ 100' v2/migrations/002_amount_currency.sql
```

```text title="stdout"
3:UPDATE orders SET amount = amount_cents / 100.0, currency = 'EUR';
7:UPDATE customer_totals SET total = total_cents / 100.0;
```

```shell title="app/"
export REV=v2
docker compose up -d --build --wait
orders migrate
```

```text title="stderr"
applied 002_amount_currency.sql
```

Place the three orders of step 2.3 again, then read the state:

```shell title="app/"
curl -s 127.0.0.1:58080/customers/42/total
orders stats
```

```text title="stdout"
{"customer_id":42,"orders":47,"total":"22426.77"}
postgres  10003 orders, 5045549.29 in all
kafka     10003 events, worker 0 behind
```

Both numbers are the expected ones of step 2.3.

:::tip[The same loop for an agent]
An agent that builds and rolls out the services might work the same way: `app/` is its own to build, run and replace, and
a migration that breaks the data costs one rollback of `env/`. [`arcave mcp`](../reference/cli/mcp.md) gives the
agent the savepoint and the rollback as tools of its own.
:::

## Doing this in your project

1. **Put everything that keeps state on a volume into one compose project** — the database, the broker, Redis,
   MinIO. One savepoint then holds all of it, and one rollback returns all of it together.
2. **Join the two projects on the environment's network.** The environment's compose file names it, and the
   services' file joins it as `external`; a rollback of the environment keeps it, and the services on it:

   ```yaml
   # the environment's compose file
   networks:
     default:
       name: <name>

   # the services' compose file
   networks:
     default:
       name: <name>
       external: true
   ```

3. **Leave out what a registry already holds.** `arcave.image.capture: "false"` and
   `arcave.writable-layer.capture: "false"` on a service keep its savepoints down to the volumes; see
   [Capture labels](../providers/compose/capture_labels.md).
4. **Let the services reconnect.** The environment is away for seconds during a savepoint and a rollback; a service
   that caches its data in memory is restarted after a rollback: `docker compose restart <service>`.

## Clean up

```shell title="app/"
docker compose down
git restore v2/migrations/002_amount_currency.sql
```

```shell title="env/"
arcave down
arcave session remove --force baseline
```

```text title="stdout"
Took down orders-env
  deployed  before-v2 (01a240d5-bdb1-7562-bc08-2b1b2075d1d5) · session baseline
  dropped   2 containers, 2 volumes, 1 network
Removed session 01a240d5-bc12-7f3a-8e54-1d9c6b2a7f08 · freed 8.7 MB
```

`arcave down` removes the environment with its volumes; `session remove --force baseline` deletes `baseline` whole; the next `savepoint create` makes it anew.
The images `orders:v1` and `orders:v2` stay.
