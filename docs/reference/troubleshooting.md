---
title: Troubleshooting
description: "Finding what went wrong by the error arcave reports — a held project, session or compose project lock, a missing config, a taken name, a stale current session, encryption and config errors — each with what happened and what to do."
keywords: [arcave troubleshooting, interrupted rollback, safety snapshot, project lock, health check, cdc, restic]
---

# Troubleshooting

Each entry names the symptom as arcave reports it, what happened, and what to do. An interrupted rollback has a page of its own: [Interrupted rollback](interrupted_rollback.md).

The compose provider's errors — the daemon, the compose project, its volumes, labels and hooks, `cdc` — are in [Troubleshooting](../providers/compose/troubleshooting.md).

## What status warns of

Every warning of [`arcave status`](cli/status.md) carries a code; [its table](cli/status.md#what-the-warnings-say) says, per code, what happened and what to do. A warning states only what is so: the fix is here, in the documentation, so it does not drift from what arcave does.

## Another arcave command is running

```text
another arcave command is already running in this project
```

Another arcave process holds the lock on `.arcave/lock`. Only commands that change something take it, `arcave gc` (`--dry-run` included) among them — `savepoint list`, `session list` and `session current` always run. The lock is not a queue — a second run fails rather than waiting.

```shell
ps aux | grep '[a]rcave'
```

Usual causes: a background `arcave mcp` server serving an agent, a CI job that has not finished, a fork (`session create --from`) still copying, a second terminal. The lock is released when the holding process exits, a crash included — it is an operating-system lock, not a file arcave has to clean up. If nothing is running, retry.

## Session locked by another command

```text
session … is locked by …
```

Another arcave command — possibly on another machine sharing the store — holds the session's lock, `sessions/<session>.lock.json`, and did not free it within 60 seconds. The message names its operation, host and pid. Wait for it to finish and retry.

A crashed holder stops renewing its lock, and the lock is taken over 30 seconds later: nothing needs to be deleted by hand.

## Compose project locked on the daemon

```text
compose project … is locked on the daemon by …
```

Another arcave command works on the same compose project through the same Docker daemon — from another checkout, another session or another machine — and did not finish within 60 seconds. `savepoint create`, `rollback`, `up`, `down` and `gc` take this lock; the message names the holder's operation, host, pid, arcave project and session. Wait for it to finish and retry.

The lock is a volume named `arcave-lock-<compose project>-…`. A crashed holder stops renewing it, and it is taken over 30 seconds later: don't delete it by hand.

## Compose project lock on the daemon lost

```text
compose project lock on the daemon lost
```

The command could not renew its lock on the daemon — the daemon stopped answering, or the lock's volume was removed — and stopped before its next destructive step. Run it again; an interrupted rollback recovers as in [An interrupted rollback](interrupted_rollback.md#an-interrupted-rollback).

## Session lock lost

```text
session lock lost
```

The command could not renew its session lock for too long — the store stopped answering, or the machine slept — and stopped before another command could take the lock over. What it was writing is not committed; run it again.

## Config not found

```text
config is not found: run 'arcave init' if not yet initialized
```

Either the project was never initialised, or you are not in its directory: the project is the working directory — `.arcave/config.yaml`, the store's relative path, `.arcave/lock` and the current session all resolve against it. `--config` picks another file, not another project.

```shell
arcave init                                     # initialise here
cd /path/to/project && arcave savepoint list    # or run it from the project's directory
```

## Environment deployed from elsewhere

Error: `the environment was deployed from elsewhere`

[`arcave down`](cli/down.md) found an environment a rollback or an `up` of another session deployed — or of another arcave project, which the message names. Nothing was removed. Run the down in that session, as the message says, or pass `--force` if the environment is yours to end whoever built it. [`arcave status`](cli/status.md) shows the deployment first.

## Capture directory not empty

Error: `capture directory is not empty`

An earlier run was interrupted after it started writing and before it committed a record. Its objects are the last copy of whatever that run captured. Look before removing:

```text
<storage.directory.path>/arcave/projects/<project>/sessions/<session>/compose/<compose-project>/019e843e-1650-7000-8000-000000000000/
```

If there is no `savepoint.json` there, nothing lists what is in it and nothing puts it back. Its `heartbeat.json` says whether the run that wrote it failed, and [`arcave gc`](cli/gc.md) deletes such a directory — `--dry-run` only names it.

## Savepoint committed, project not back

```text
savepoint 019e843e-1650-7000-8000-000000000000 committed; bringing the project back: …
```

**The savepoint exists and is complete.** Only what came after the commit failed — the restart, or a `post-capture` hook. Note the id and do not take another savepoint to compensate.

What failed after the commit, for a compose project: [`savepoint … committed; bringing the project back`](../providers/compose/troubleshooting.md#savepoint-committed-project-not-back).

## Savepoint name taken

Error: `savepoint name is already taken`

Names are unique within a compose project and session. Pick another name, or remove the old savepoint first. In a loop, put something unique in the name, such as a run id.

## Current session no longer exists

Error: `the current session no longer exists`

`.arcave/current_session` names a session that was deleted, from another machine or by hand in the store. arcave refuses rather than quietly falling back to `baseline`. Run `arcave session unset` to return to `baseline`, or `arcave session set <session>` to pick another.

## Encrypted store refuses to open

* `invalid store key`
* `the store is encrypted to another key`
* `the store is encrypted`

Each is refused before anything is stopped. Export the key the store was encrypted to as `ARCAVE_ENCRYPTION_KEY`, in the form `AGE-SECRET-KEY-PQ-1…` as `age-keygen` makes it, or an older `AGE-SECRET-KEY-1…`, and keep `encryption.enabled: true` in the config. A lost key can't be recovered. See [`encryption`](configuration.md#encryption).

## Turning encryption on for a project with data

Error: `the arcave project holds data written without encryption`

**What happened.** `encryption.enabled: true` was set over an arcave project that already holds savepoints or sessions written without encryption. arcave encrypts nothing in place, so it refuses the project rather than mark it encrypted and leave its data unreadable. Nothing was written: the data is where it was. `arcave status` reports the same refusal as an unreadable store and exits `1`.

**Way out 1 — keep the project plain.** Turn `encryption.enabled` off again (or unset `ARCAVE_ENCRYPTION_ENABLED`); every command works as before.

**Way out 2 — move what you need into an encrypted project, by hand.** For each savepoint you want to keep:

1. With encryption off and the old `project.name`, `arcave rollback <savepoint>`.
2. With encryption on and a new `project.name`, `arcave savepoint create <name>`.

Ids, creation times and safety snapshots do not carry over. Remove the old project's tree from the store once you no longer need it.

## An unknown key fails the command

```text
resolve config: unmarshal config: invalid config: decoding failed due to the following error(s):

'project' has invalid keys: nam
```

Unknown keys are an error, not a value quietly ignored. Check the key against [Configuration](configuration.md); arcave never rewrites the file on its own, so fix it by hand. `arcave init --override` regenerates it from the defaults, but it takes no storage settings: if your storage pointed somewhere non-default, edit it back into the file afterwards, since savepoints under the old path stop being visible otherwise.

## Storage directory does not exist

An absolute `storage.directory.path` must already exist. Only a relative one materialises on first use — the asymmetry is what keeps a typo from growing a fresh tree somewhere unexpected.

```shell
mkdir -p /srv/arcave/myapp
```

## An environment variable is ignored, or fails the command

`ARCAVE_<KEY>` reaches every config key, whether or not your config file carries it. A variable that seems ignored names no key: check the spelling, with dots replaced by underscores, as in `ARCAVE_BACKENDS_CDC_RESTORE_MODE`. A flag you passed also beats it.

Its value is validated like the file's, so a stale or invalid one fails the command even if the file never mentions that key. Check `env | grep ARCAVE_`. See [Environment variables](environment_variables.md#which-keys-a-variable-reaches).

## JSON output is mixed with log lines

It is not — check which stream you are reading. Results go to stdout, logs and the live progress tree to stderr.

```shell
arcave savepoint list 2>/dev/null | jq .
ID=$(arcave savepoint create nightly | jq -r .id)
```

## The result is text, not JSON

When stdout is a terminal, arcave prints the result as text for a person to read. It prints JSON when stdout is a pipe or a file, and `--format json` (or `ARCAVE_FORMAT=json`) asks for it anywhere. Under `--progress json`, stdout carries a JSON line per step event before the result — the result is the last line, `{"type":"result",…}`; see [Output](output.md#result-format).

Exceptions: `arcave --version` prints a plain version line, and `arcave mcp` writes nothing to stdout at all.

## Next step

[Limitations](limitations.md) — which of these are constraints rather than faults.
