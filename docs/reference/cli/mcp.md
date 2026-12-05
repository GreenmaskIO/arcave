---
title: arcave mcp
description: Serve arcave's savepoint and session workflows to an AI agent as MCP tools over stdio — registration, the stdout contract, the session pin, and what one server can address.
keywords: [arcave mcp, MCP server, AI agent, model context protocol, stdio, docker compose]
---

# arcave mcp

Serves arcave's workflows as MCP tools.

```text title="Synopsis"
arcave mcp [--session <id|name>]
```

No arguments and no flags of its own; `--session` is the [global flag](index.md#global-flags), and here it pins the server — see [Sessions](#sessions). The fifteen tools — four for savepoints, `up` and `down` for the environment, seven for sessions, `gc` and `status` — their arguments and their output shapes are in [MCP tools](../mcp/index.md).

`arcave mcp` takes no `-p/--project-name`: one server addresses many compose projects, and each tool call names the one it means. Every call wires the store and the daemon clients for the project it names and releases them when the call returns.

## Sessions

A savepoint or environment tool works in the session its `session` argument names. Without one, it works in:

* **the pinned session**, when the server was started with `--session` or `ARCAVE_SESSION`. The pin is resolved once at startup, to an id — a session created later under the same name is not the pinned one — and a server whose `--session` names no session refuses to start. A pinned server refuses `session_set` and `session_unset`, and `session_remove` refuses the pinned session unless `force` is set.
* otherwise **the current session**, `.arcave/current_session`, read on every call — the same pointer `arcave session set` writes, so `session_set` from an agent moves your own shell too.
* otherwise `baseline`.

Pin the server when an agent should stay in one line of work whatever you do in your shell:

```json title=".mcp.json"
{
  "mcpServers": {
    "arcave": {
      "command": "arcave",
      "args": ["mcp", "--session", "agent-work"]
    }
  }
}
```

## Transport

JSON-RPC 2.0 over stdio. The agent host launches `arcave mcp` as a child process and speaks to it over the standard streams: no HTTP server, no port, no network configuration.

`arcave mcp` writes **nothing** to stdout — that stream is the protocol channel. Logs still go to stderr in whatever `--log-format` says, so a host can surface them without corrupting the protocol; `arcave --log-format json mcp 2> arcave-mcp.log` keeps a record of what an agent did. Run by hand, `arcave mcp` sits waiting for JSON-RPC on stdin.

## Registration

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

Start the server **in the project directory**: `.arcave/config.yaml` is resolved against the working directory exactly as it is for the CLI.

## Errors

- **`config is not found`:** the server does not start: run `arcave init`.
- **`session not found`:** the server does not start: fix `--session`.
- **`another arcave command is already running in this project`:** A call that changes something fails at once; call again later.
- **`rollback to savepoint … was interrupted`:** `savepoint_create`, `up` and `down` are refused; recover with `rollback`.

A tool call runs the same workflow the CLI runs, under the same rules: the project is stopped and started again, the project lock is claimed, and a failed rollback replays its safety snapshot. A rollback of a project that is not running takes the [cold-start path](rollback.md#rolling-back-a-project-that-is-not-running), with `compose.leftover_volumes` from the config. `rollback.safety_snapshot` is the default for the `rollback` tool, whose `safety_snapshot` argument overrides it per call. A savepoint an agent takes is listed and applied by the CLI, and the reverse.

## Next step

[MCP tools](../mcp/index.md) — the fifteen tools, their arguments and what they return.
