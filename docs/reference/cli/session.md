---
title: arcave session
description: Create, list, remove and switch sessions — the independent lines of savepoints inside a project.
keywords: [arcave session, session create, fork, branch, docker compose, savepoint]
---

# arcave session

Creates, lists, removes and switches [sessions](../../concepts/sessions.md).

None of the `session` commands touches the Docker daemon, and none of them takes `-p`: a session holds every compose project of the project directory.

```text title="Synopsis"
arcave session create [--name <name>] [--from <session>]
arcave session list [--all] [--sort desc|asc]
arcave session show [<id|name>|current|latest]
arcave session remove [--force] <id|name>
arcave session set <id|name>
arcave session unset
arcave session current
```

| Command | What it does |
|---|---|
| [`session create`](session_create.md) | Opens a new line of savepoints, empty or copied from another session. |
| [`session list`](session_list.md) | The project's sessions, with their size and savepoint counts. |
| [`session show`](session_show.md) | One session and its savepoints, every compose project at once. |
| [`session remove`](session_remove.md) | Removes a session and everything under it. |
| [`session set`](session_set.md) | Makes a session the current one. |
| [`session unset`](session_unset.md) | Clears the current session, back to `baseline`. |
| [`session current`](session_current.md) | Prints the session a command would work in, and what named it. |

## Naming the session a command works in

Every command works in exactly one session. The first of these that is set names it:

| Where | How | `session current` says |
|---|---|---|
| Flag | `--session feat/add-new-table` | `current (--session)` |
| Environment | `export ARCAVE_SESSION=feat/add-new-table` | `current (ARCAVE_SESSION)` |
| Current session | `arcave session set feat/add-new-table`, kept in `.arcave/current_session` | `current (set by session set)` |
| None of them | `baseline`, the default session | `current (default session)` |

`baseline` is created by the first `savepoint create` in it, like `session create --name baseline` would; until then it does not exist. `savepoint list` is empty; `rollback`, `up`, `down`, `savepoint remove` and `gc` naming no session are refused with `no savepoint has been taken in the default session yet; take one with 'arcave savepoint create'`; naming it — `--session baseline`, `session show`, `session set`, `session remove` or `session create --from` — finds no session, as for any name no session carries; `session list` leaves it out; `session current` and `session unset` print `Session baseline (not created yet)`.

Each form takes an id or a name: arcave looks the value up as a name first, then as an id. The flag and the variable **override** the current session, and that is what the output points out, so a forgotten `ARCAVE_SESSION` shows up the first time you look: `session list` adds `Current session overridden by ARCAVE_SESSION; without it: feat/add-new-table.` below its table, `session show` adds `(ARCAVE_SESSION)` to its title, and `session current` always names the source, with `; without it: …` on an override. An override that names the very session it would hide — or one whose hidden session cannot be told, the pointer broken — gets no footer in `session list`, and `session current` drops the tail. In JSON it is `current_source`: `{"source": "flag" | "env" | "pointer" | "default", "overrides": {"id": …, "name": …}}`, `overrides` only on an override that hides another session.

Two words name a session by its role instead: `current`, the session a command works in when it names none, and `latest`, the newest session. They are accepted only where a session is read or copied — `session show` and `session create --from` — and refused in `--session` and `ARCAVE_SESSION`. No session may be named either. **Creating a session does not switch you into it** — run `session set` to make it the current one. [`session show`](session_show.md) lists what a session holds, every compose project at once.

The current session is local to the host: `.arcave/current_session` sits beside `.arcave/config.yaml` and is not in the store, so another machine reading the same store keeps its own. If the session it names has been deleted, commands that name no session are refused rather than quietly falling back to `baseline`:

Error: `the current session no longer exists`

## Errors

These come from any command that resolves a session; each subcommand's page lists its own.

- **`session not found`:** check `arcave session list`.
- **`… sessions are named …`:** name it by id.
- **`current and latest name a session to show or copy, …`:** name the session to work in.
- **`the current session no longer exists`, `the current-session pointer cannot be read`:** `arcave session unset`, or `arcave session set <session>`.

## Next step

[`arcave session create`](session_create.md) — open a new line of savepoints.
