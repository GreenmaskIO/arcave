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

## A savepoint's parent

A savepoint records its **parent**: the savepoint the environment stood at when this one was taken — the one taken before it, or the one a rollback or an `up` built the environment from. `savepoint list` in JSON carries it as `parent`.

The parent is the environment's history, not a claim about the data. A savepoint depends on nothing its parent holds, a rollback never reads it, and removing the parent breaks nothing. An environment you tore down and brought up again outside arcave keeps its history: its next savepoint still names the one before.

The first savepoint of an environment arcave did not build has no parent. How arcave knows where an environment stands is the provider's: the compose provider keeps [a head marker](../providers/compose/internals.md#the-head-marker) on the daemon, which [`arcave status`](../reference/cli/status.md#the-head-and-the-deployment) shows as `head`.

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
