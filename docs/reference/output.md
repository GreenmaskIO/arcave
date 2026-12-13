---
title: Output and exit codes
description: "arcave's output contract — JSON results on stdout, logs on stderr, the savepoint record, progress and the exit codes."
keywords: [arcave output, JSON, stdout, stderr, exit codes, jq, docker compose]
---

# Output and exit codes

**Results are JSON on stdout. All logs are on stderr.** That split is the contract: a script or an agent parses stdout and never has to pick data out of prose. `--progress json` is the one mode that puts more on stdout, and it says so line by line — see [Progress](#progress). A person gets the result as text instead when stdout is a terminal — see [Result format](#result-format).

```shell title="stdout carries the result, and nothing else"
ID=$(arcave savepoint create nightly | jq -r .id)
```

Three exceptions: `arcave --version` prints a plain version line, [`arcave mcp`](cli/mcp.md) writes nothing at all to stdout — that stream is its JSON-RPC channel — and [`arcave init`](cli/init.md) prints nothing either; it reports the file it wrote through the log stream.

## Result format

`--format` (or `ARCAVE_FORMAT`) decides how the result is printed:

| Case | stdout |
|---|---|
| `--format text` | text |
| `--format json` | JSON |
| `--format auto`, the default, stdout a terminal | text |
| `--format auto`, stdout a pipe or a file | JSON |
| `--progress json` | the JSON stream; `--format text` beside it is refused |

`auto` asks only where stdout goes (the `--progress json` stream aside) — not `--progress log`, `--log-format` or where stderr goes — so `ID=$(arcave savepoint create)` captures JSON even on a terminal. Text is for reading, not parsing — its shape may change; a type of result the text printer does not know is printed as JSON.

```text title="savepoint create, as text"
✔ savepoint.create nightly         15.4s
├── ✔ project.introspect            0.2s
├── ✔ savepoint.hold                0.4s
├── ✔ savepoint.capture            12.1s
└── ✔ savepoint.release             2.7s

Savepoint nightly · 01a188c4-1650-7000-8000-000000000001 · 19:45:35 · stored 4.7 MB
            count     size   stored
  volumes       3  48.8 MB   4.7 MB
  layers        4   275 MB  44.1 KB
  images        4   1.1 GB        0

Warnings (1)
  ! worker has no volumes: only its writable layer is held

  roll back:  arcave -p myapp rollback nightly
```

`size` is what the savepoint holds and `stored` what it added to the store; the rows are the provider's kinds, and the title's `stored` is the savepoint's total. `Warnings (N)` lists what puts the data at risk first, then what only informs, each hint after a `→`. On a terminal the title is bold and the warnings yellow; written to a file, or under `NO_COLOR`, the text carries no color.

Beside a text result the final tree keeps every stage of the run as a line with its time, and below the stages only what the result does not say: a step that failed, or warned of something the result leaves out, with its path from the root. A failed run that prints no result leaves the whole tree, and its error once, as the `Error:` line below it; a partial `gc` prints its result and keeps only what that result does not say. The final tree writes five warnings per step at most and counts the rest; `--progress log` shows all of them.

## Exit codes

```text
0    success
1    failure — the error is reported on stderr, or as the last line under --progress json
130  interrupted by Ctrl-C or SIGTERM
```

The first Ctrl-C lets the command unwind through its own cleanup and then exits `130`; a second one exits `130` at once. A savepoint that committed but whose services would not start exits `1` with the id in the message; the savepoint is complete either way.

## Progress

`--progress` decides how a run shows what it is doing; the result stays the result whatever it says.

- **`tty`** draws the workflow as a live tree on stderr — every step, the bytes of every volume and layer — a bar where the total is known exactly, when a volume or layer is restored and for every `cdc` volume, and the bytes with their rate while a capture runs — a warning under the step it concerns — and leaves the final tree in the scrollback before the result goes to stdout. Only warnings print above the tree unless a level is set, by `--log-level`, `ARCAVE_LOG_LEVEL` or `log.level` in the config. `auto`, the default, picks it when stderr is a terminal and `log.format` is `text`.
- **`log`** writes one log record per step event, named by its path in the tree:

  ```text
  INF rollback[sp1]/rollback.apply/volume.restore/volume[volume-named-myapp_pgdata] bytes=1.2GB/1.2GB elapsed=8.1s status=succeeded
  ```

  Warnings the result repeats are logged too: the log is the whole run, the result its summary. Log records are colored only on a terminal; written to a file, or under `NO_COLOR`, they carry no color.

- **`json`** puts the whole run on stdout as JSON lines, one per event, and the result last:

  ```json
  {"type":"progress","event":{"node":3,"status":"started","open":{"parent":1,"step":{"kind":"savepoint.hold","type":"workflow"}},"sample":{"elapsed_ns":0},"at":"…"}}
  {"type":"progress","event":{"node":3,"status":"succeeded","sample":{"elapsed_ns":2100000000},"at":"…"}}
  {"type":"result","result":{ … }}
  ```

  A failure ends the stream with `{"type":"error","error":"…"}` instead, and a partial `gc` with its result and its `error` on one line. A failure before the output exists — an unreadable config, a bad flag — is still plain text on stderr. `node` is the step's id — the Go API calls it `StepID` — and `open.parent` its parent's. Rebuild the tree by `open.parent`; each later event of a node replaces its state whole, but a `warned` or resource event's `msg` is that event's alone: the node's own `msg` is the last plain update's.

### Step kinds

Every node's `open.step.kind` is one of these: an action is `<namespace>.<action>`, an object a bare noun, its key in `step.id` or its name in `step.name`. The kinds below are the ones a workflow opens itself, and they are the stream's contract. Every other kind is the provider's, opened under them: shown as it is, not promised. The compose provider's are in [Step kinds](../providers/compose/output.md#step-kinds).

| Kind | What it is |
|---|---|
| `savepoint.create`, `savepoint.remove`, `rollback`, `up`, `down`, `gc`, `session.fork`, `session.remove` | the root of the command that ran |
| `session.lock` | the wait for another holder of the session's lock; reported only when there is one |
| `compose.lock` | the wait for another holder of the compose project's lock on the daemon; reported only when there is one |
| `savepoint.drop` → `savepoint` | the savepoints a remove takes; under `gc.erase`, each retired safety snapshot |
| `rollback.prepare`, `rollback.safety-snapshot`, `rollback.apply`, `rollback.revert`, `rollback.cleanup` | a rollback's phases |
| `session.copy` → `key` | a fork's copy, one `key` per top-level directory or object |
| `gc.find` | what gc found to delete |
| `gc.retain` | picking the safety snapshots past the retention, in every compose project |
| `gc.erase` | the deletions |

[`arcave mcp`](cli/mcp.md) always logs its progress: a tool's answer is its result alone.

Compose's own per-object events are the compose provider's: see [Compose's events](../providers/compose/output.md#composes-events).

## What each command prints

Each command's page describes its result whole, every field included, under **Output**.

| Command | stdout |
|---|---|
| [`init`](cli/init.md) | nothing |
| [`savepoint create`](cli/savepoint_create.md#output) | one savepoint record |
| [`savepoint list`](cli/savepoint_list.md#output) | an array of savepoint records |
| [`savepoint remove`](cli/savepoint_remove.md#output) | what was removed, or would be |
| [`rollback`](cli/rollback.md#output) | the savepoint applied, what was restored, the safety snapshot |
| [`up`](cli/up.md#output) | the savepoint applied, what was restored, what `--force` dropped |
| [`down`](cli/down.md#output) | what was taken down |
| [`session …`](cli/session.md) | a session record, an array of them, or what was removed |
| [`gc`](cli/gc.md#output) | the report |
| [`mcp`](cli/mcp.md) | nothing — the stream is the protocol |
| [`status`](cli/status.md#output) | one status object, printed before the error when the status is partial |

JSON is indented two spaces and ends with a newline.

## The savepoint record

The one shape four commands are built from: `savepoint create` prints it, `savepoint list` prints an array of it, `savepoint remove` puts it in `removed`, and `rollback` puts it in `rolled_back_to`.

```json
{
  "id": "019e843e-1650-7000-8000-000000000000",
  "name": "before-migration",
  "description": "before the v2 schema",
  "labels": { "arcave-safety-snapshot": "true" },
  "created_at": "2026-06-01T19:41:12.123456789Z",
  "provider": "compose",
  "summary": {
    "units": [ … ],
    "notices": [ … ]
  },
  "detail": { … the provider's … }
}
```

| Field | Type | Meaning |
|---|---|---|
| `id` | string | A UUIDv7 in canonical form, assigned at capture. |
| `name` | string | What you passed, or `""`. Always `""` for a safety snapshot. |
| `description` | string | What you passed, or `""`. |
| `labels` | object | Omitted unless the record carries marks. `arcave-safety-snapshot: "true"` is the one arcave sets. |
| `taken_before_rollback_to` | object | A safety snapshot's alone: `{id, name}` — the savepoint the rollback it was taken before went to, as it was named then; `name` is `""` for an unnamed one. It may since have been removed. Omitted on any other savepoint. |
| `parent` | object | The savepoint the environment stood at when this one was taken: `{session: {id, name}, id, name}`, as both were named then. Either may since have been removed, and the session may be another one: the environment came from there. It is the environment's history, not where the data came from — an environment torn down and rebuilt outside arcave keeps its parent. Omitted when nothing said where the environment stood: the first savepoint of an environment arcave did not build, or one whose head marker names a session this arcave project's store does not hold. A safety snapshot carries one like any savepoint. See [the head marker](../providers/compose/internals.md#the-head-marker). |
| `created_at` | string | RFC3339Nano. |
| `provider` | string | The provider that took the savepoint and alone reads its `detail`: `compose`. |
| `summary` | object | What the provider sums the savepoint up as — what arcave prints and judges by. Derived on every read; the record on disk carries none. |
| `detail` | object | The provider's own body of the savepoint. arcave carries it as is and does not interpret it. |

Each field is omitted when empty, except `id`, `name`, `description`, `created_at`, `provider` and `summary.units`.

What a savepoint captures follows the `capture` defaults in the config and the `arcave.*` labels in the compose file — see [Capture labels](../providers/compose/capture_labels.md).

### `summary`

```json
{
  "units": [
    { "kind": "volumes", "count": 1, "size_bytes": 41172480, "stored_bytes": 3948691 },
    { "kind": "layers", "count": 1, "size_bytes": 83887104, "stored_bytes": 214016 },
    { "kind": "images", "count": 1, "size_bytes": 453246976, "stored_bytes": 453246976 }
  ],
  "notices": [
    { "message": "worker has no volumes: only its writable layer is held" }
  ]
}
```

| Field | Entries | Meaning |
|---|---|---|
| `units` | `{kind, count, size_bytes, stored_bytes}` | What the savepoint holds by kind, the rows of the text summary; the kinds are the provider's. `size_bytes` is what the units hold, `stored_bytes` what this capture added to the store. |
| `notices` | `{message, hint, severe}` | What the savepoint does not hold, the severe first — the summary's `Warnings`. `hint` and `severe` are omitted when unset. |

`notices` is omitted when empty.

`detail` is the provider's body; the compose provider's, with its kinds and what its notices spell out, is in [`savepoint create`](../providers/compose/output.md#savepoint-create) and [`detail`](../providers/compose/output.md#detail).

## Reading it

```shell title="The id of the savepoint just taken"
ID=$(arcave savepoint create nightly | jq -r .id)
```

```shell title="The newest savepoint in the store"
arcave savepoint list | jq -r 'max_by(.created_at).id'
```

```shell title="Ids and names, one savepoint a line"
arcave savepoint list | jq -r '.[] | "\(.id)  \(.name)"'
```

```shell title="What the newest savepoint added to the store"
arcave savepoint list | jq '[.[0].summary.units[].stored_bytes] | add'
```

```shell title="Layer bytes stored against layer bytes captured"
arcave savepoint list | jq '[.[] | .summary.units[] | select(.kind == "layers") | {size: .size_bytes, stored: .stored_bytes}]'
```

```shell title="What a savepoint left out"
arcave savepoint list | jq '.[0].summary.notices // "nothing"'
```

```shell title="Results only, in a noisy terminal"
arcave savepoint list 2>/dev/null | jq .
```

## Next step

[MCP tools](mcp/index.md) — the tools an agent calls, each with its result.
