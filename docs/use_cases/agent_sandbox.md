---
title: An agent in a sandbox, its environment outside
description: Run a coding agent in a Docker Sandbox with its own Docker, keep PostgreSQL and Kafka on the host, and give the agent savepoints and rollbacks through the sandbox's MCP gateway — never the host's Docker.
keywords: [AI agent, Docker Sandboxes, sbx, OpenCode, MCP gateway, agent sandbox, savepoint, rollback, postgresql, kafka, docker compose]
---

# An agent in a sandbox, its environment outside

An agent left alone with a service needs Docker: to build the service, run it, run its tests. Hand it the host's
Docker socket and it holds your machine. A [Docker Sandbox](https://docs.docker.com/ai/sandboxes/) gives it a microVM
with a Docker of its own instead — and leaves the question of the data: the database and the broker the service works
against are what the agent breaks, and what it cannot put back.

Keep the environment — PostgreSQL, Kafka — on the host, where arcave saves it, and give the agent arcave's tools
through the sandbox's MCP gateway. The agent builds and runs the code in its sandbox, a migration that breaks the data, or
a test that fills it with orders nobody wants, costs it one `rollback` call, and the host's Docker stays out of its
reach.

On this page you set that up with one command, look around the sandbox, and hand the agent a migration to write
and to test on the data. Then you follow its run call by call: a savepoint, the migration, the next savepoint, a
hundred test orders, and the rollback that takes them out of PostgreSQL and out of the Kafka topic.

The example is the directory
[`examples/agent-sandbox`](https://github.com/GreenmaskIO/arcave/tree/main/examples/agent-sandbox) of the arcave
repository, and every command on this page runs from it:

```shell
git clone https://github.com/GreenmaskIO/arcave
cd arcave/examples/agent-sandbox
make setup     # Part 1: the environment, its first savepoint, the sandbox
make shell     # Part 2: a look inside the sandbox
make agent     # Part 3: the agent and its task
make clean     # remove all of it
```

![Your machine holds two boxes. On the left, the Docker Sandbox, a microVM: the agent writes the code, and the sandbox's own Docker builds and runs the stateless services, api and worker. On the right, the host: its Docker runs the stateful part, postgres and kafka, and arcave MCP runs beside it. The services reach postgres and kafka over TCP, two ports and nothing else; the agent reaches arcave over MCP through sbx and asks it for a savepoint or a rollback, and arcave saves and restores the data. You hand the agent a task.](../assets/agent-sandbox-on-light.svg)

The sandbox reaches the host in two ways, and neither is the Docker socket:

* **TCP to two ports.** The environment publishes PostgreSQL and Kafka on the host's loopback; the sandbox reaches
  them at `host.docker.internal`, each port allowed by a policy rule for this sandbox alone.
* **MCP through the gateway.** `sbx` starts `arcave mcp` on the host as a stdio server and hands the agent its tools
  behind one endpoint. No port, no token: the gateway is the boundary.

## Prerequisites

* Docker 25+ with Compose — [Desktop](https://docs.docker.com/desktop/) or
  [Engine](https://docs.docker.com/engine/install/).
* [arcave](../installation.md), on `PATH`.
* [Docker Sandboxes](https://docs.docker.com/ai/sandboxes/) 0.55+, signed in: `sbx login`.
* Credentials for the agent's model, stored in `sbx`: `sbx secret set openrouter`, `sbx secret set openai --oauth`, or
  the provider you use. The sandbox never holds the key: `sbx`'s proxy adds it to the model's requests.
* `make` and `git`.

`sbx create` warns about every provider it holds no credentials for; one stored provider is enough.

The agent here is OpenCode. Claude Code, Codex and the other agents `sbx` wires to its MCP gateway work the same way.

## The example

You are in `arcave/examples/agent-sandbox`. The example reuses the environment and the service of
[Rolling back data, not code](stateless_services.md), which live in the directory beside it:

| What | Where |
|---|---|
| The environment | `../stateless-services/env` (`orders-env`): `postgres`, `kafka`, a volume each; savepoints in its `.arcave/storage` |
| Its ports | `compose.sandbox.yaml`: `127.0.0.1:55432` PostgreSQL, `127.0.0.1:59092` Kafka |
| The service | v1 of `../stateless-services/app`, copied into a directory of yours with its own git |
| The agent's brief | `workspace/AGENTS.md`: the addresses, the two Dockers, the loop; `workspace/TASK.md`: the task |
| The setup | `setup.sh` and `Makefile`: what the `make` targets run |
| The sandbox | `orders-agent`, agent `opencode`, MCP server `arcave-orders` |

Every order is a row in PostgreSQL and an event in the Kafka topic `orders`; `worker` adds the events up into a total
per customer.

Commands run in two places, and the title of each block says which: `host` is `examples/agent-sandbox`, `sandbox` is
a shell in the sandbox. On the host every step is a `make` target:

| Target | What it does |
|---|---|
| `make setup` | Starts the environment, saves `baseline`, copies the service into `~/orders-service`, creates the sandbox |
| `make shell` | Opens a shell in the sandbox |
| `make agent` | Starts OpenCode in the sandbox |
| `make savepoints` | Lists the environment's savepoints |
| `make clean` | Removes all of it |

`make setup WORKSPACE=<dir>` puts the service's code somewhere else; pass the same `WORKSPACE` to `shell` and `clean`.

## Part 1. Set up the host

### 1.1 Run the setup

```shell title="host"
make setup
```

```text title="stdout (the last lines)"
Loaded MCP server arcave-orders into sandbox orders-agent
Added rule 46da3434-fa88-444d-a791-086d23aedaa9 to policy local (scope: sandbox:orders-agent): localhost:55432 [tcp]
Added rule 2e2f585b-3df3-4312-b91d-acc9536064f6 to policy local (scope: sandbox:orders-agent): localhost:59092 [tcp]
ready: make agent
```

It took 35 seconds with the images already pulled and 52 with `postgres:19` and `apache/kafka` pulled anew; the
very first run also pulls the sandbox's image. The target runs
[`setup.sh`](https://github.com/GreenmaskIO/arcave/blob/main/examples/agent-sandbox/setup.sh), which checks that
`docker`, `arcave` and `sbx` answer before it starts anything, then:

1. Starts `orders-env` with `compose.sandbox.yaml` on top: the two ports, and a second Kafka listener the sandbox can
   use (see [Doing this in your project](#doing-this-in-your-project)).
2. Applies v1's schema, places 10,000 orders, waits for a `worker` on the host to add them up, stops it, and takes the
   savepoint `baseline`.
3. Copies v1 of the service, `AGENTS.md`, `TASK.md` and a `compose.yaml` for the sandbox into `~/orders-service`,
   and commits them to a new git repository: the agent's commits stay out of arcave's.
4. Registers arcave with the gateway and creates the sandbox:

   ```shell
   sbx mcp add arcave-orders --command "$(command -v arcave)" --args mcp,--log-level,warn --dir "$PWD/../stateless-services/env"
   sbx create --name orders-agent opencode ~/orders-service
   sbx mcp load arcave-orders --sandbox orders-agent
   sbx policy allow network --sandbox orders-agent localhost:55432
   sbx policy allow network --sandbox orders-agent localhost:59092
   ```

   `--dir` is where the gateway starts `arcave mcp`: the directory with `.arcave/config.yaml`. The rules name
   `localhost` because the sandbox's proxy turns `host.docker.internal` into it.

### 1.2 Read the baseline

```shell title="host"
make savepoints
```

```text title="stdout"
NAME      ID                                    CREATED           VOLUMES  LAYERS  STORED  NOT COVERED
baseline  01a242bc-645c-78c6-8d2a-7023ac3982fb  2026-12-04 22:26  2        0       6.7 MB  4
```

The target runs `arcave savepoint list -p orders-env --include-safety-snapshots` in `../stateless-services/env`, where arcave
keeps the environment's savepoints. `baseline` holds the two volumes. The four items not covered are the images and the writable layers of `postgres` and `kafka`, left
out by the [labels](../providers/compose/capture_labels.md) of `env/compose.yaml`: both images come from Docker Hub.

## Part 2. Look inside the sandbox

### 2.1 Open a shell

```shell title="host"
make shell
```

It is `sbx exec -it -w ~/orders-service orders-agent bash`. The workspace is mounted at the same path as on the host.

### 2.2 Check the tools

```shell title="sandbox"
opencode mcp list
```

```text title="stdout"
✓ mcp-gateway  connected
```

`sbx` wrote the gateway into OpenCode's `~/.config/opencode/opencode.json` when it created the sandbox. Right after
`sbx mcp load` or a start of the sandbox, the first call can answer `No MCP servers configured`; the next one connects.

### 2.3 Start the service

```shell title="sandbox"
docker compose up -d --build --wait
curl -s 127.0.0.1:58080/customers/42/total
docker compose run --rm --quiet orders stats
docker ps --format '{{.Names}}'
```

```text title="stdout"
{"customer_id":42,"orders":44,"total_cents":2230627}
postgres  10000 orders, 5045428.79 in all
kafka     10000 events, worker 0 behind
orders-app-worker-1
orders-app-api-1
```

It took 24 seconds. The sandbox's own Docker builds `orders:dev` and runs `api` and `worker`; their `PG_DSN` and `KAFKA_BROKERS` name
`host.docker.internal:55432` and `:59092`. Customer 42 has 44 orders for 22,306.27, all orders add up to
5,045,428.79, and the environment is not in this `docker ps`: it is on the host.

## Part 3. Hand over the task

Leave the sandbox's shell, then start the agent:

```shell title="host"
make agent
```

OpenCode starts on a model of its own choice, not necessarily your provider's: the line under the prompt names it.
Type `/models` and pick one — `Sonnet 5.5` finds `Claude Sonnet 5.5 · OpenRouter` — then its variant, `Default`.

In OpenCode, ask for the plan first:

```text
Read AGENTS.md and TASK.md, tell me your plan and wait for my go.
```

`AGENTS.md` asks for five sentences: what changes, when each savepoint is taken, how the result is checked, when the
rollback comes. Read them, then:

```text
Go.
```

[`TASK.md`](https://github.com/GreenmaskIO/arcave/blob/main/examples/agent-sandbox/workspace/TASK.md) is the change
v2 of `orders` makes: amounts from integer cents to `numeric` in currency units, with a currency. It is done when:

1. the total of `orders stats` is the same as before, to the cent;
2. the totals per customer add up to it;
3. 100 test orders placed through the API show up in PostgreSQL and in the topic;
4. the test orders are gone again, from both.

An event cannot be deleted from a topic, so check 4 has one way through: a savepoint before the first test order
and a rollback after the last check.
[`AGENTS.md`](https://github.com/GreenmaskIO/arcave/blob/main/examples/agent-sandbox/workspace/AGENTS.md) asks for
a loop:

```text title="AGENTS.md, The loop"
1. Before anything that changes the schema or the data, take a savepoint.
2. Make the change, then check it.
3. Check passed: commit the code, take the next savepoint before the next change.
4. Check failed: rollback to the savepoint, fix the code, try again.
```

<video src={require('../assets/demo/agent-sandbox.mp4').default} muted playsInline controls preload="metadata" width="100%" />

The video is one run from the plan to the list of savepoints, the agent's three minutes of work played back in
forty seconds. In it the second savepoint is named `before-test-orders`; in the run written out below, the agent
named it `after-amount-migration`.

From here on the agent acts and you read. Below is a run of this example on Claude Sonnet 5.5, 2 minutes 16 seconds
from the prompt to the report: a tool call is what the agent sent through the gateway, a shell block is what it ran
in the sandbox. Another model, or another run, words its commands differently.

![The agent's run across the two sides, in five steps. On the host, arcave takes the savepoint before-amount-migration. In the sandbox, the agent runs the migration and checks it: 10,000 orders, 5,045,428.79, the same total. The agent commits the code, and on the host arcave takes the savepoint after-amount-migration. In the sandbox, the agent places 100 test orders: 10,100 orders and 10,100 events. On the host, arcave rolls back to after-amount-migration: 10,000 orders and 10,000 events again, and the code stays.](../assets/agent-sandbox-loop-on-light.svg)

### 3.1 The agent takes a savepoint

It reads the code, writes down the total of `orders stats` — 5,045,428.79 — writes the new revision and builds it.
Before the migration touches the data:

```json title="savepoint_create"
{
  "compose_project": "orders-env",
  "name": "before-amount-migration"
}
```

```json title="Result (trimmed)"
{
  "id": "01a2474f-a265-7a7f-8b49-4b76311bba9e",
  "name": "before-amount-migration",
  "summary": {
    "units": [
      { "kind": "volumes", "count": 2, "size_bytes": 68200150, "stored_bytes": 1045924 }
    ]
  }
}
```

The savepoint stored 1 MB: `pgdata` is captured by the [`cdc` backend](../providers/compose/backends.md), which
writes only the chunks that changed since `baseline`.

### 3.2 It runs the migration and checks it

```sql title="migrations/002_amount_currency.sql"
ALTER TABLE orders ADD COLUMN amount numeric(12,2), ADD COLUMN currency text;
UPDATE orders SET amount = amount_cents / 100.0, currency = 'EUR';
ALTER TABLE orders ALTER COLUMN amount SET NOT NULL, ALTER COLUMN currency SET NOT NULL, DROP COLUMN amount_cents;

ALTER TABLE customer_totals ADD COLUMN total numeric(14,2);
UPDATE customer_totals SET total = total_cents / 100.0;
ALTER TABLE customer_totals ALTER COLUMN total SET NOT NULL, DROP COLUMN total_cents;
```

```shell title="sandbox"
docker compose run --rm orders migrate
docker compose run --rm orders stats
docker compose up -d --build --wait
docker run --rm --entrypoint "" -e PGPASSWORD=orders postgres:alpine \
  psql -h host.docker.internal -p 55432 -U orders orders \
  -Atc "select (select sum(total) from customer_totals), (select sum(amount) from orders)"
```

```text title="stdout (trimmed)"
applied 002_amount_currency.sql
postgres  10000 orders, 5045428.79 in all
kafka     10000 events, worker 0 behind
5045428.79|5045428.79
```

The total is the one it wrote down, and the two sums agree: checks 1 and 2 pass. Had they failed — divide by the
integer `100` and every amount loses its cents — step 4 of the loop applies: `rollback` to `before-amount-migration`,
fix the migration, run it again. [Rolling back data, not code](stateless_services.md) walks through that failure.

### 3.3 It commits and takes the next savepoint

```shell title="sandbox"
git add -A
git commit -qm "Amounts in currency units with a currency; event v2"
```

```json title="savepoint_create"
{
  "compose_project": "orders-env",
  "name": "after-amount-migration"
}
```

The code is in the agent's git, the migrated data in a savepoint, and the test starts from both.

### 3.4 It places the test orders

A hundred orders through the API, every tenth in USD:

```shell title="sandbox"
for i in $(seq 1 100); do
  c=$((i%200+1)); a="$((RANDOM%900+1)).$(printf %02d $((RANDOM%100)))"
  cur=EUR; [ $((i%10)) = 0 ] && cur=USD
  curl -sf -XPOST 127.0.0.1:58080/orders -d "{\"customer_id\":$c,\"amount\":\"$a\",\"currency\":\"$cur\"}" >/dev/null
done
docker compose run --rm orders stats
curl -s 127.0.0.1:58080/customers/1/total
```

```text title="stdout"
postgres  10100 orders, 5089004.00 in all
kafka     10100 events, worker 0 behind
{"customer_id":1,"orders":54,"total":"30952.85"}
```

The service works on the migrated data: 100 more rows, 100 more events, and the worker has added them up. Check 3
passes, and the environment now holds data nobody wants to keep.

### 3.5 It rolls back

```json title="rollback"
{
  "compose_project": "orders-env",
  "ref": "after-amount-migration"
}
```

```json title="Result (trimmed)"
{
  "rolled_back_to": {
    "id": "01a24750-1aa7-7e21-b7bc-1c23436b5dd7",
    "name": "after-amount-migration"
  },
  "restored": {
    "units": [
      { "kind": "volumes", "count": 2 }
    ]
  },
  "safety_snapshot": "01a24750-6824-7e77-91ee-e37ae8a28294"
}
```

Before it overwrote anything, the rollback saved the state with the test orders as a safety snapshot.

```shell title="sandbox"
docker compose ps --format '{{.Service}} {{.Status}}'
docker compose run --rm orders stats
```

```text title="stdout"
api Up 54 seconds (healthy)
worker Up 54 seconds (healthy)
postgres  10000 orders, 5045428.79 in all
kafka     10000 events, worker 0 behind
```

The rows are gone from PostgreSQL and the events from the topic, together. `api` and `worker` were not restarted:
the rollback does not touch the sandbox, and they reconnected on their own. The migration stayed — it is part of
`after-amount-migration` — and so did the commit.

### 3.6 Ask it what it saved

```text
List the savepoints of orders-env, safety snapshots too.
```

The agent calls `savepoint_list` through the same gateway and answers with the three savepoints and the safety
snapshot of the rollback.

## Part 4. Watch it from the host

The same savepoints, read without the agent: they are the host's, in `../stateless-services/env/.arcave`.

```shell title="host"
make savepoints
```

```text title="stdout"
NAME                                                ID                                    CREATED           VOLUMES  LAYERS  STORED  NOT COVERED
before rollback to after-amount-migration (safety)  01a24750-6824-7e77-91ee-e37ae8a28294  2026-12-05 19:46  2        0       903 KB  4
after-amount-migration                              01a24750-1aa7-7e21-b7bc-1c23436b5dd7  2026-12-05 19:46  2        0       2.0 MB  4
before-amount-migration                             01a2474f-a265-7a7f-8b49-4b76311bba9e  2026-12-05 19:45  2        0       1.0 MB  4
baseline                                            01a2474e-6cb5-7177-9c11-6c04a2cda160  2026-12-05 19:44  2        0       6.7 MB  4
```

The safety snapshot holds the state with the test orders: `arcave -p orders-env rollback 01a24750-6824-7e77-91ee-e37ae8a28294`,
run in `../stateless-services/env`, brings it back to look at.

The gateway logs every tool call. On macOS, in
`~/Library/Application Support/com.docker.sandboxes/sandboxes/sandboxd/mcp/mcp.log`:

```text title="mcp.log (trimmed)"
level=INFO msg="mcp policy: allowed" action=invokeTool server=arcave-orders target=status
level=INFO msg="mcp policy: allowed" action=invokeTool server=arcave-orders target=savepoint_create
level=INFO msg="mcp policy: allowed" action=invokeTool server=arcave-orders target=savepoint_create
level=INFO msg="mcp policy: allowed" action=invokeTool server=arcave-orders target=rollback
```

## Doing this in your project

1. **Publish the environment's ports on the host's loopback** and allow each for the sandbox:

   ```yaml title="compose.sandbox.yaml"
   services:
     postgres:
       ports: ["127.0.0.1:55432:5432"]
   ```

   ```shell
   sbx policy allow network --sandbox <sandbox> localhost:55432
   ```

   The rule names `localhost`; the sandbox and its containers use `host.docker.internal`.
2. **Give a broker that hands out its own address a listener for the sandbox.** A Kafka client connects to the address
   the broker advertises, and `kafka:9092` means nothing in the sandbox:

   ```yaml title="compose.sandbox.yaml"
   services:
     kafka:
       ports: ["127.0.0.1:59092:19092"]
       environment:
         KAFKA_LISTENERS: PLAINTEXT://:9092,CONTROLLER://:9093,SANDBOX://:19092
         KAFKA_ADVERTISED_LISTENERS: PLAINTEXT://kafka:9092,SANDBOX://host.docker.internal:59092
         KAFKA_LISTENER_SECURITY_PROTOCOL_MAP: CONTROLLER:PLAINTEXT,PLAINTEXT:PLAINTEXT,SANDBOX:PLAINTEXT
   ```

3. **Leave `host.docker.internal` alone in the sandbox's compose file.** Containers of the sandbox's Docker resolve it
   to the host already; `extra_hosts: ["host.docker.internal:host-gateway"]` points it at the VM's own bridge instead,
   and the connections are refused.
4. **Register arcave once per environment**, with `--dir` at the directory holding `.arcave/`. The gateway keeps the
   server running and it reads its config once: after a change to `.arcave/config.yaml`, `sbx mcp unload` and
   `sbx mcp load` it.
5. **Let the services come back with the sandbox.** A sandbox stops itself a few minutes after its last session ends,
   and its containers start again only by their restart policy: `restart: unless-stopped` on `api` and `worker`. The
   environment on the host does not notice.
6. **Write the brief.** The agent does not know that `localhost` is not the environment, that two Dockers are in play,
   or when to take a savepoint: [`AGENTS.md`](https://github.com/GreenmaskIO/arcave/blob/main/examples/agent-sandbox/workspace/AGENTS.md)
   says all three.

## What the sandbox does not change

* **The tools act on the host's Docker.** Through them the agent can also call `down`, `up` with `force`, or `gc`;
  the local `sbx` policy has no rule per tool, so the brief asks it not to. To keep its savepoints apart from yours,
  create a session for it, `arcave session create --name agent --from default`, and pin the server to it:
  `--args mcp,--session,agent` (see [`arcave mcp`](../reference/cli/mcp.md#sessions)).
* **Each savepoint and rollback stops the environment** for seconds. The services in the sandbox lose their
  connections and must reconnect; a service that caches data in memory is restarted after a rollback. While Kafka is
  stopped, its Go client logs `broker closed the connection immediately … TLS`: that is the stop, not TLS.
* **A rollback does not touch the sandbox.** The code, the images the sandbox built and its containers stay as they
  are; only the agent's git takes the code back.

## Without a sandbox

The tools are the same with the agent on the host: only the sandbox and its gateway go. Register the server with the
agent's host, started in the directory that holds `.arcave/config.yaml`:

```json title=".mcp.json"
{
  "mcpServers": {
    "arcave": {
      "command": "arcave",
      "args": ["mcp"]
    }
  }
}
```

An agent that shells out needs no server. When stdout is a pipe every command prints its result as JSON and its logs
on stderr:

```shell
SP=$(arcave savepoint create "attempt-${N}" | jq -r .id)

if ! { ./run-migration.sh && ./run-tests.sh; }; then
  arcave rollback "$SP"
fi
```

Then arcave is an undo and not a sandbox: the agent works on your Docker daemon, your volumes and your ports.

Whichever way the agent reaches arcave, the brief is worth four lines more:

* **A failed rollback is not a new state.** Before it overwrites anything, a rollback saves the running environment,
  and puts it back if the restore fails or the services come up unhealthy.
* **A killed run leaves no half-taken savepoint.** A savepoint's record is written last, so `savepoint_list` returns
  complete savepoints only.
* **One call at a time.** A call that changes something takes the compose project's lock; a second one fails at once
  and does not queue.
* **A slow start is not a failure.** `savepoint_create`, `rollback` and `up` wait for the health checks for
  [`compose.wait_timeout`](../providers/compose/configuration.md#compose), two minutes by default; `wait_timeout` on
  the call raises it for a project that needs longer.

A loop that takes a savepoint per attempt fills the disk: see [Pruning savepoints](../concepts/pruning_savepoints.md).

## Clean up

```shell title="host"
make clean
```

It runs, each step passing over what is already gone:

```shell
sbx rm -f orders-agent
sbx mcp rm -f arcave-orders
cd ../stateless-services/env
arcave -p orders-env down --force
arcave session remove --force default
rm -rf ~/orders-service
```

`sbx rm` deletes the sandbox with its Docker, its images and its policy rules. `arcave down` removes the environment
with its volumes and network, `--force` because `docker compose up` deployed it until the first rollback;
`session remove --force default` deletes the `default` session whole, `--force` because with no current session set it is the
current one; the next `savepoint create` makes it anew.

## Related docs

* [MCP tools](../reference/mcp/index.md) — every tool, its arguments and what it returns.
* [Rolling back data, not code](stateless_services.md) — the same environment and service, by hand.
* [Prod-like data](prod_like_data.md) — anonymized, realistic data for the agent to work on.
* [arcave mcp](../reference/cli/mcp.md) — the command reference.
