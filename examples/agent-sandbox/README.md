# An agent in a Docker Sandbox, its environment on the host

OpenCode works on a service in a [Docker Sandbox](https://docs.docker.com/ai/sandboxes/); the service's PostgreSQL
and Kafka run on the host, and the agent saves and rolls them back through arcave's MCP tools. The agent never gets
the host's Docker socket: arcave runs on the host behind the sandbox's MCP gateway, and the sandbox reaches the
environment's two ports and nothing else of the host.
The walkthrough with the output of every step:
[An agent in a sandbox, its environment outside](https://github.com/GreenmaskIO/arcave/blob/main/docs/use_cases/agent_sandbox.md).

| What | Where |
|---|---|
| The environment | `../stateless-services/env` (`orders-env`): PostgreSQL, Kafka; savepoints in `../stateless-services/env/.arcave/storage` |
| Its ports for the sandbox | `compose.sandbox.yaml`: `127.0.0.1:55432` PostgreSQL, `127.0.0.1:59092` Kafka's second listener |
| The service | v1 of `../stateless-services/app`, copied into a directory of yours with its own git; built and run by the sandbox's Docker |
| The agent's brief | `workspace/AGENTS.md` (addresses, the two Dockers, the loop), `workspace/TASK.md` (the task) |
| arcave | MCP server `arcave-orders`, registered with `sbx mcp add`, run on the host in `../stateless-services/env` |
| The sandbox | `orders-agent`, agent `opencode` |

```
host                                             sandbox (microVM)
  docker: orders-env — postgres, kafka  ◄─ TCP ── OpenCode, the service's code
            ▲ Docker API                          docker: api, worker
  arcave mcp ◄── sbx MCP gateway ◄─────────────── MCP tools: savepoint_create, rollback, …
```

The task is the one v2 of `orders` solves: amounts from integer cents to `numeric` with a currency. The agent takes
a savepoint, migrates, checks the totals, takes the next savepoint, places 100 test orders through the API, and rolls
back to take them out of PostgreSQL and out of the topic.

Needs Docker 25+, `make`, `git`, arcave on `PATH`, `sbx` 0.55+ signed in (`sbx login`), and credentials for OpenCode's model stored
in `sbx` (`sbx secret set openrouter`, `sbx secret set anthropic`, or `sbx secret set openai --oauth`). OpenCode
starts on a model of its own choice: `/models` picks your provider's.

## Run

From `examples/agent-sandbox`:

```shell
make setup          # WORKSPACE=<dir> for another directory than ~/orders-service
make agent
```

`make shell` opens a shell in the sandbox, `make savepoints` lists what the agent saved. `setup.sh` starts the environment with its ports, applies v1's schema and data, takes the savepoint `baseline`,
copies the service into `~/orders-service`, registers arcave's MCP server and creates the sandbox with rules for the
two ports. In OpenCode:

```text
Read AGENTS.md and TASK.md, then do the task.
```

## Clean up

```shell
make clean
```

It removes the sandbox, the MCP server, the environment with its volumes and the network `orders`, its savepoints
and `~/orders-service`.
