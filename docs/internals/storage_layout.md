---
title: Storage layout
description: Where arcave writes — the store root and its segments, a session's and a savepoint's own directories, how a volume is named, the blobs and images savepoints share, and the host-local files under .arcave/.
keywords: [arcave storage layout, store root, object id, savepoint directory, deduplication, restic]
---

# Storage layout

Everything arcave stores lives under one root, computed from the [storage](../reference/configuration.md#storage) path — `storage.directory.path`, or the `prefix` of a bucket, a container or an SFTP directory:

```text
<path or prefix>/arcave/projects/<project>/sessions/<session>/compose/<compose-project>/
```

Four things are named there, outermost first:

| Segment | What it is | What it accepts |
|---|---|---|
| `arcave` | The static namespace every store is rooted under. Not configurable. | — |
| `<project>` | The storage tenant, `project.name`. | Starts with `[a-z0-9]`, continues with `[a-z0-9_-]` |
| `<session>` | The session — the line of savepoints, and the lifetime everything below it dies with. | A canonical UUID; the default session `baseline` is `00000000-0000-0000-0000-000000000001` |
| `<compose-project>` | The compose project, named per invocation with `-p`. | Starts with `[a-z0-9]`, continues with `[a-z0-9_-]` |

The static `arcave` segment is what bounds every write and every delete: point the path at `/etc` and arcave operates in `/etc/arcave`. Each segment below it is checked against an allowlist rather than a denylist, because a list of what a path segment must *not* be is never provably complete.

An [encrypted](../reference/configuration.md#encryption) arcave project keeps a marker beside its sessions — the one object it stores in plaintext, naming the public key it is encrypted to and nothing secret:

```text
projects/<project>/
  encryption.json                              {"recipient": "age1…"}
  sessions/…                                   every object below is an age file
```

The marker is what refuses a plain host over an encrypted arcave project, and a host with another key; no marker is no encryption, and the first encrypted command that writes to the store writes it; a command that only reads never does. Object names, directories and sizes are the same as in an unencrypted store, give or take 200 bytes per object and 16 per 64 KiB.

`compose/` has a reserved sibling for a second timeline that is not built yet, which is why the compose project sits one level down rather than at the root.

## Inside a session

```text
sessions/<session>/
  session.json                                 the session's record — written last, deleted first
  heartbeat.json                               the state of the fork that wrote the tree
  compose/<compose-project>/                   one store root per compose project
sessions/<session>.lock.json                   the session's lock, while a command holds it
```

The lock lies beside the session's directory, not in it, and exists only while a command works in the session; see [One session at a time across hosts](guarantees.md#one-session-at-a-time-across-hosts).

A session directory without `session.json` is not a session: no `--session` finds it, and only `session list --all` shows it, with the status its `heartbeat.json` gives. The default session `baseline` has no record; it always exists. See [Sessions](../concepts/sessions.md).

## Inside a compose project's store root

```text
<compose-project root>/
  019e843e-1650-7000-8000-000000000000/        a savepoint, named by its id
    savepoint.json                             the record — written last, and it is the commit
    heartbeat.json                             the state of the capture that wrote the tree
    …                                          what the provider captured
  019e8488-3ac8-7000-8000-000000000000/        the next savepoint
  …                                            what the provider keeps beside the savepoints
```

A savepoint id is a canonical UUID, so a directory that is not one is never mistaken for a savepoint.

**The record is the commit.** `savepoint.json` is written after everything it names; a capture that died before it leaves a directory nothing lists and nothing puts back. Its `heartbeat.json` says how that capture ended; [`arcave gc`](../reference/cli/gc.md) deletes the directory whatever it says, since no capture runs while gc holds the session's lock. That rule and its consequences are [the savepoint flow](how_it_works.md#the-savepoint-flow).

What the compose provider writes there — a savepoint's own files, object ids, the blobs and images its savepoints share, the `cdc` repositories — is in [Internals](../providers/compose/internals.md).

## Moving a savepoint

Everything about one savepoint is under its own directory, except what it shares with the other savepoints of its compose project. Copying a whole compose project's store root moves every savepoint in it, and arcave finds them again as soon as the storage path, `project.name` and `-p` point at the same three segments. In an [encrypted](../reference/configuration.md#encryption) store, copy `encryption.json` along with it: the objects open only with the key of the arcave project that wrote them, which is in your config, not in the store. What the compose provider shares: [Moving a savepoint](../providers/compose/internals.md#moving-a-savepoint).

## On the host

Two files under the project's `.arcave/` belong to the machine, not to the store, and are never copied with it:

| File | What it is |
|---|---|
| `.arcave/lock` | The lock every command that changes something takes. |
| `.arcave/current_session` | The current session, set by `session set`, cleared by `session unset`. |

The marker an interrupted rollback leaves is neither here nor in the store: it is a volume on the daemon, `arcave-inflight-<compose project>-<uuid>` — see [the inflight marker](guarantees.md#the-interrupted-rollback-marker).

## Next step

[Requirements](../providers/compose/requirements.md) — what the machine underneath has to provide. Nothing on this page asks anything of the filesystem.
