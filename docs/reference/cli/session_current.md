---
title: arcave session current
description: Print the arcave session a command would work in right now, and whether a flag or variable overrides the current one.
keywords: [arcave session current, current session, ARCAVE_SESSION, docker compose]
---

import Tabs from '@theme/Tabs';
import TabItem from '@theme/TabItem';

# arcave session current

Prints the record of the session a command would work in right now — the one `--session` or `ARCAVE_SESSION` names, else the current session, else `baseline` — and which of them named it, with what an override hides. It changes nothing and takes no lock. Before the first `savepoint create` creates `baseline`, a command naming no session prints `Session baseline (not created yet) · current (default session)`, and the JSON carries `name` and no `id`. The rules are in [Naming the session a command works in](session.md#naming-the-session-a-command-works-in).

```text title="Synopsis"
arcave session current
```

## Output

```shell
ARCAVE_SESSION=baseline arcave session current
```

<Tabs groupId="output">
<TabItem value="terminal" label="Terminal" default>

```text title="stdout"
Session baseline · 019a0a8e-3b52-7c1d-8e4f-6a2b9d0c5e17 · current (ARCAVE_SESSION; without it: feat/add-new-table)
```

</TabItem>
<TabItem value="json" label="JSON">

```json title="stdout"
{
  "id": "019a0a8e-3b52-7c1d-8e4f-6a2b9d0c5e17",
  "name": "baseline",
  "created_at": "2026-10-08T09:30:00Z",
  "current_source": {
    "source": "env",
    "overrides": {"id": "019a0c2f-4a6d-7e4b-9a2c-1d5e8b7a4c31", "name": "feat/add-new-table"}
  }
}
```

</TabItem>
</Tabs>

| Field | Meaning |
|---|---|
| `id` | The session's id. Omitted while `baseline` is not created yet. |
| `name` | Its name, or `""`. |
| `created_at` | RFC 3339. Omitted while `baseline` is not created yet. |
| `from` | `{"session": <id>}`, the session it was forked from. Omitted for one created empty. |
| `current_source` | What named it: `source` is `flag` (`--session`), `env` (`ARCAVE_SESSION`), `pointer` (`session set`) or `default` (nothing: `baseline`). `overrides`, `{"id", "name"}`, is the session the flag or the variable hides — present only when it hides another. |

## Errors

- **`session not found`:** the `--session` or `ARCAVE_SESSION` value names no session; check `arcave session list`.
- **`current and latest name a session to show or copy, …`:** name the session to work in.
- **`the current session no longer exists`, `the current-session pointer cannot be read`:** `arcave session unset`, or `arcave session set <session>`.

## Next step

[`arcave session show`](session_show.md) — what that session holds.
