---
title: MCP tools
description: "The fifteen tools arcave's MCP server exposes, the session a call works in, and where the tools differ from the CLI — one page per tool."
keywords: [arcave MCP tools, savepoint_create, rollback, up, down, session_create, AI agent, model context protocol]
---

# MCP tools

[`arcave mcp`](../cli/mcp.md) exposes fifteen tools: four for savepoints, [`up`](up.md) and [`down`](down.md) for the environment, seven for sessions, [`gc`](gc.md) and [`status`](status.md). Each savepoint and environment tool takes the compose project it acts on as an argument, so one server addresses every project on the machine.

Every tool runs the workflow the CLI runs, under the same rules: the project is stopped and started again, the project lock is claimed, and a rollback of a running project that fails replays its safety snapshot. What an agent takes, you list; what you take, an agent rolls back to.

## Tools

| Tool | What it does | CLI |
|---|---|---|
| [`savepoint_create`](savepoint_create.md) | Captures a savepoint. | [`arcave savepoint create`](../cli/savepoint_create.md) |
| [`savepoint_list`](savepoint_list.md) | Lists the savepoints. | [`arcave savepoint list`](../cli/savepoint_list.md) |
| [`savepoint_remove`](savepoint_remove.md) | Removes savepoints. | [`arcave savepoint remove`](../cli/savepoint_remove.md) |
| [`rollback`](rollback.md) | Returns the environment to a savepoint. | [`arcave rollback`](../cli/rollback.md) |
| [`up`](up.md) | Brings the environment up from a savepoint. | [`arcave up`](../cli/up.md) |
| [`down`](down.md) | Ends the environment arcave deployed. | [`arcave down`](../cli/down.md) |
| [`gc`](gc.md) | Finds and deletes garbage; a dry run by default. | [`arcave gc`](../cli/gc.md) |
| [`status`](status.md) | Shows what runs for the environment. | [`arcave status`](../cli/status.md) |
| [`session_create`](session_create.md) | Creates a session, empty or forked from another. | [`arcave session create`](../cli/session_create.md) |
| [`session_list`](session_list.md) | Lists the sessions. | [`arcave session list`](../cli/session_list.md) |
| [`session_show`](session_show.md) | Shows one session. | [`arcave session show`](../cli/session_show.md) |
| [`session_remove`](session_remove.md) | Removes a session. | [`arcave session remove`](../cli/session_remove.md) |
| [`session_set`](session_set.md) | Makes a session the current one. | [`arcave session set`](../cli/session_set.md) |
| [`session_unset`](session_unset.md) | Clears the current session. | [`arcave session unset`](../cli/session_unset.md) |
| [`session_current`](session_current.md) | Shows the session a call works in. | [`arcave session current`](../cli/session_current.md) |

The `session_*` tools reach no Docker daemon and take no `compose_project`: a [session](../../concepts/sessions.md) holds every compose project of the arcave project.

## Which session a call works in

Each savepoint and environment tool takes an optional `session`, by name or id, for that call only. Without it, the call works in the session the server was pinned to with `--session` or `ARCAVE_SESSION`, else in the current session (`.arcave/current_session`, shared with your own shell), else in `baseline`. `baseline` is created by the first `savepoint_create` in it; until then `savepoint_list` returns none, and `rollback`, `up`, `down`, `savepoint_remove` and `gc` are refused: `no savepoint has been taken in the default session yet; take one with savepoint_create`. See [`arcave mcp`](../cli/mcp.md#sessions).

## Where the tools differ from the CLI

* **Lists come wrapped in an object.** `savepoint_list` answers `{"savepoints": […]}` and `session_list` `{"sessions": […]}`, where the CLI prints the bare array.
* **A lock error says what to wait for.** A call refused because another run holds the project lock reads `another arcave command is already running in this project: a session fork holds the lock for its whole copy, as does a savepoint or rollback for its run; retry when it finishes`.
* **An error's fix is spelled for the tools.** A refusal an argument gets past names it (`pass force to delete it, every savepoint it holds included`), and an interrupted rollback names the call that recovers: `recover by calling rollback with session …, compose_project myapp and ref 019e8491-04c8-7000-8000-000000000000`. An unparseable `before_date` is reported as `invalid before-date timestamp "2026-06-01": …; before-date takes an RFC 3339 timestamp, e.g. 2026-06-01T00:00:00Z`.

## Next step

[Requirements](../../providers/compose/requirements.md) — what has to be true of the machine before any of this runs.
