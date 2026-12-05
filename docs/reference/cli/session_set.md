---
title: arcave session set
description: Make an arcave session the current one, so commands that name no session work in it.
keywords: [arcave session set, current session, switch session, docker compose]
---

import Tabs from '@theme/Tabs';
import TabItem from '@theme/TabItem';

# arcave session set

Makes a session the current one: every command given no `--session` and no `ARCAVE_SESSION` works in it from then on, and so does an [`arcave mcp`](mcp.md) server started without `--session`. It writes `.arcave/current_session` — see [Naming the session a command works in](session.md#naming-the-session-a-command-works-in).

```text title="Synopsis"
arcave session set <id|name>
```

## Output

```shell
arcave session set feat/add-new-table
```

<Tabs groupId="output">
<TabItem value="terminal" label="Terminal" default>

```text title="stdout"
Session feat/add-new-table · 019a0c2f-4a6d-7e4b-9a2c-1d5e8b7a4c31 · from 00000000-0000-0000-0000-000000000001
```

</TabItem>
<TabItem value="json" label="JSON">

```json title="stdout"
{"id": "019a0c2f-4a6d-7e4b-9a2c-1d5e8b7a4c31", "name": "feat/add-new-table", "created_at": "2026-10-10T12:00:00Z",
 "from": {"session": "00000000-0000-0000-0000-000000000001"}}
```

</TabItem>
</Tabs>

| Field | Meaning |
|---|---|
| `id` | The session's id. |
| `name` | Its name, or `""`. |
| `created_at` | RFC 3339. Omitted for `baseline`. |
| `from` | `{"session": <id>}`, the session it was forked from. Omitted for one created empty. |

## Errors

- **`session not found`:** check `arcave session list`.
- **`… sessions are named …`:** name it by id.

## Next step

[`arcave session current`](session_current.md) — check which session a command works in now.
