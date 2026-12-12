---
title: arcave session create
description: Open a new arcave session — empty, or a full copy of another session's savepoints and data.
keywords: [arcave session create, fork, branch, session, docker compose, savepoint]
---

import Tabs from '@theme/Tabs';
import TabItem from '@theme/TabItem';

# arcave session create

Opens a new line of savepoints. Without `--from` it is empty. With `--from`, it is a copy of that session: every compose project, every savepoint and the data they name. The copy keeps each savepoint's id and name, so `v1.0` in `baseline` is `v1.0` in the new session too.

```text title="Synopsis"
arcave session create [--name <name>] [--from <session>]
```

## Flags

| Flag | Default | Description |
|---|---|---|
| `--name` | — | The session's name. What you address it by; the id is assigned either way. |
| `--from` | — | The session to copy, by name or id; `current` for the session you work in, `latest` for the newest. `baseline` is a session like any other, there to copy once the first `savepoint create` has created it. |

Global flags apply — see [the CLI reference](index.md#global-flags).

## Before you fork

**A fork deploys nothing.** The running compose project keeps running whatever it ran. To put a savepoint of the new session into the daemon, roll back to it there; that [`rollback`](rollback.md) takes its usual safety snapshot first.

**The commands that follow have to name the session.** `arcave session set feat/add-new-table`, `--session=feat/add-new-table`, or `ARCAVE_SESSION` in the shell — see [Naming the session a command works in](session.md#naming-the-session-a-command-works-in). Otherwise they keep working in the session they worked in before. A `savepoint create` in the new session right after the fork captures what is running now — the state of the line you came from — which is a fine way to start.

**A fork costs the size of the session it copies.** The two lines share nothing, so nothing one of them writes can reach the other. Check the source's `size_bytes` in [`session list`](session_list.md) before you copy a large one.

**The copy holds the project's lock until it is done.** Meanwhile every arcave command in the project directory that changes something — `savepoint create`, `rollback`, `savepoint remove`, the other `session` commands that write — is refused with `another arcave command is already running in this project`, in any session. `savepoint list`, `session list`, `session current` and `savepoint remove --dry-run` take no lock and keep working. Nothing is printed while it copies; one line goes to stderr when the copy is done. A fork that fails or is interrupted creates no session and leaves what it copied in the store: `session list --all` shows it as `failed`, and [`session remove <id>`](session_remove.md) gives the space back.

## Output

```shell
arcave session create --name feat/add-new-table --from baseline
```

<Tabs groupId="output">
<TabItem value="terminal" label="Terminal" default>

```text title="stdout"
Session feat/add-new-table · 019a0c2f-4a6d-7e4b-9a2c-1d5e8b7a4c31 · from 019a0a8e-3b52-7c1d-8e4f-6a2b9d0c5e17
```

</TabItem>
<TabItem value="json" label="JSON">

```json title="stdout"
{
  "id": "019a0c2f-4a6d-7e4b-9a2c-1d5e8b7a4c31",
  "name": "feat/add-new-table",
  "created_at": "2026-10-10T12:00:00Z",
  "from": {"session": "019a0a8e-3b52-7c1d-8e4f-6a2b9d0c5e17"}
}
```

</TabItem>
</Tabs>

| Field | Meaning |
|---|---|
| `id` | The new session's id. |
| `name` | Its name, or `""`. |
| `created_at` | RFC 3339. |
| `from` | `{"session": <id>}`, the session it was copied from. Omitted without `--from`. |

## Errors

- **`session not found`:** the `--from` session does not exist; check `arcave session list`.
- **`… sessions are named …`:** name the `--from` session by id.
- **`session name is already taken`:** pick another name; another session's id counts as taken.
- **`invalid session name`:** not blank; `current` and `latest` are reserved.
- **`the partial session is not committed`:** the fork failed; `arcave session remove <id>` gives the space back.
- **`another arcave command is already running in this project`:** wait for it to finish.

## Next step

[`arcave session set`](session_set.md) — make the new session the current one.
