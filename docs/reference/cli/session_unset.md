---
title: arcave session unset
description: Clear the current arcave session, so commands that name none work in baseline again.
keywords: [arcave session unset, current session, baseline, docker compose]
---

import Tabs from '@theme/Tabs';
import TabItem from '@theme/TabItem';

# arcave session unset

Clears the current session, so commands that name none work in `baseline` again. It is also the way out when the current session has been deleted.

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
Session baseline · 00000000-0000-0000-0000-000000000001
```

</TabItem>
<TabItem value="json" label="JSON">

```json title="stdout"
{"id": "00000000-0000-0000-0000-000000000001", "name": "baseline"}
```

</TabItem>
</Tabs>

| Field | Meaning |
|---|---|
| `id` | `baseline`'s id. |
| `name` | `baseline`. |
| `created_at` | Omitted: `baseline` has none. |
| `from` | Omitted: `baseline` was forked from none. |

## Next step

[`arcave session set`](session_set.md) — make another session the current one.
