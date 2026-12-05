---
title: Savepoints
description: A savepoint is a consistent snapshot of the whole environment — its id, name and description, `latest`, and why it never changes once taken.
keywords: [arcave savepoint, savepoint id, latest, immutable, savepoint record]
---

# Savepoints

A **savepoint** is a consistent snapshot of the whole environment. What it holds is the provider's to say: the compose provider's is in [What a savepoint holds](../providers/compose/what_a_savepoint_holds.md).

It has an id — a UUID (version 7) assigned by arcave — and optionally a name and a description that you assign.

[Output](../reference/output.md#the-savepoint-record) has the record a savepoint carries, field by field.

A savepoint is **immutable**. Its record and what only it holds live under one directory named by its id, but not everything it names does: what the provider shares between savepoints lies beside them. Copying `<id>/` alone does not move a savepoint — see [Moving a savepoint](../internals/storage_layout.md#moving-a-savepoint).

## Savepoint id, name, and `latest`

Three ways to refer to a savepoint, and which one you mean is decided by the token itself:

| Token | Resolves as |
|---|---|
| `latest` | The most recently created savepoint. Reserved word. |
| A canonical UUID | An **id**. Exact, and never falls back to a name. |
| Anything else | A **name**. |

An id is the only form that reaches a hidden safety snapshot. A name can never be mistaken for one: `savepoint create` refuses a name that is itself a savepoint id.

A name matching several savepoints is an **error** that lists the candidate ids, never a silent guess. `savepoint create` refuses a name another savepoint of the compose project already carries, and a name containing `/`, so a name you create today matches one savepoint; the error guards records written before that rule.

## Reference

* [`arcave savepoint create`](../reference/cli/savepoint_create.md), [`savepoint list`](../reference/cli/savepoint_list.md), [`savepoint remove`](../reference/cli/savepoint_remove.md) — the commands.
* [The savepoint record](../reference/output.md#the-savepoint-record) — the record, field by field.
* [What a savepoint holds](../providers/compose/what_a_savepoint_holds.md) — what the compose provider captures.
