---
title: arcave session unset
description: Clear the current arcave session, so commands that name none work in the default session again.
keywords: [arcave session unset, current session, default session, docker compose]
---

import Tabs from '@theme/Tabs';
import TabItem from '@theme/TabItem';

# arcave session unset

Clears the current session, so commands that name none work in `default` again. It is also the way out when the current session has been deleted. Before the first `savepoint create` creates `default`, it prints `Session default (not created yet)`, and the JSON carries only `name`.

```text title="Synopsis"
arcave session unset
```

## Output

```shell
arcave session unset
```

<Tabs groupId="output">
<TabItem value="terminal" label="Terminal" default>

```text title="stdout"
Session default · 019a0a8e-3b52-7c1d-8e4f-6a2b9d0c5e17
```

</TabItem>
<TabItem value="json" label="JSON">

```json title="stdout"
{"id": "019a0a8e-3b52-7c1d-8e4f-6a2b9d0c5e17", "name": "default", "created_at": "2026-10-08T09:30:00Z"}
```

</TabItem>
</Tabs>

| Field | Meaning |
|---|---|
| `id` | `default`'s id. Omitted while `default` is not created yet. |
| `name` | `default`. |
| `created_at` | RFC 3339. Omitted while `default` is not created yet. |
| `from` | Omitted: `default` was forked from none. |

## Next step

[`arcave session set`](session_set.md) — make another session the current one.
