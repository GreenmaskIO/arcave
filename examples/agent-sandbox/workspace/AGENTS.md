# Working on the orders service

You are in a Docker Sandbox: a VM with its own Docker. The service's code is here; its data is not. PostgreSQL and
Kafka run on the host, in the compose project `orders-env`, and you change their state only through arcave's MCP
tools.

## Where things are

| What | Address |
|---|---|
| PostgreSQL | `host.docker.internal:55432`, user `orders`, password `orders`, database `orders` |
| Kafka | `host.docker.internal:59092`, topic `orders` |
| The service's API | `http://127.0.0.1:58080` once `api` runs |
| arcave | MCP tools `savepoint_create`, `savepoint_list`, `rollback`, `status`, … — `compose_project: "orders-env"` in every call |

`localhost` here is the sandbox, not the environment: always use `host.docker.internal`.

## Calling arcave

arcave's tools come through the sandbox's MCP gateway, the server `mcp-gateway`. In OpenCode they are called from
the `execute` tool, by that path and no other:

```js
await tools["mcp-gateway"].savepoint_create({ compose_project: "orders-env", name: "before-amount-migration" })
await tools["mcp-gateway"].rollback({ compose_project: "orders-env", ref: "before-amount-migration" })
await tools["mcp-gateway"].savepoint_list({ compose_project: "orders-env" })
```

`await search("rollback")` shows a tool's exact signature. If a call fails, read its error and fix the call; if it
still fails, stop and report it. Never change the data without a savepoint taken.

## Two Dockers

- `docker` and `docker compose` here are the sandbox's own engine. Build and run the service with them:
  `docker compose up -d --build --wait` starts `api` and `worker`; `docker compose run --rm orders <migrate|seed|stats>`
  runs the tool.
- PostgreSQL and Kafka are not in this `docker ps` and never will be. Do not start your own: the data the task is
  about is in the ones on the host.

## Say what you will do

Before the first change, tell the person your plan in five sentences: what you will change, when you take each
savepoint and under which name, how you check the result, when you roll back and to which savepoint, and which tools
you use for each. Then wait for their go. While you work, say in one sentence why before each `savepoint_create` and
each `rollback`.

## The loop

1. Before anything that changes the schema or the data — a migration, a backfill, a `seed`, an `UPDATE` by hand —
   take a savepoint: `savepoint_create` with a name that says what comes next (`before-amount-migration`).
2. Make the change, then check it: `docker compose run --rm orders stats`, and the task's own check.
3. Check passed: commit the code (`git commit`), take the next savepoint before the next change.
4. Check failed: `rollback` to the savepoint, fix the code, try again. Never repair broken data on top of a failed
   attempt — it hides what the attempt did.

Test data goes the same way: a savepoint before the first test order, a rollback after the last check. Never delete
test data by hand — a row can be deleted, the event beside it stays in the topic.

A rollback puts PostgreSQL and Kafka back as they were; your code stays as it is. `api` and `worker` reconnect on
their own; after a rollback that changed the schema, rebuild and restart them on the code that matches it.

`baseline` is the seeded data the task starts from. Do not remove it.

## Do not

- call `down`, `up`, `gc`, `savepoint_remove` or `session_remove` unless the person asks;
- connect to the data any other way than the addresses above.
