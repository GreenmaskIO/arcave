---
title: Configuration
description: "Every key of .arcave/config.yaml arcave itself reads — project, common, storage (directory, s3, azure, ssh), encryption, rollback, gc and log — with its default, its validation rule, ${VAR} interpolation and the precedence between flags, environment and file."
keywords: [arcave configuration, config.yaml, encryption, storage, s3, azure, sftp, interpolation, precedence]
---

# Configuration

arcave is configured by `.arcave/config.yaml` under the project root — the directory arcave runs in — written by [`arcave init`](cli/init.md).

It is the one file arcave reads through the operating system rather than through its own store — it is what says where that store points, so it cannot live inside it.

```yaml title="A config with every section present"
project:
    name: myapp
common:
    concurrency: 5
docker:
    host: unix:///var/run/docker.sock
compose:
    wait_timeout: 2m0s
    stop_timeout: 10s
    progress: log
    leftover_volumes: overwrite
storage:
    type: directory
    directory:
        path: .arcave/storage
encryption:
    enabled: true
snapshot:
    backend: cdc
writable_layers:
    backend: dedupcopy
capture:
    mode: stop
    writable_layers: true
    images: true
    volumes:
        named: true
        bind: true
        anonymous: true
    hooks:
        timeout: 1m0s
        on_error: fail
rollback:
    safety_snapshot: true
gc:
    safety_snapshots:
        retain_recent: 1
backends:
    fullcopy:
        compression: zstd
    cdc:
        restore_mode: incremental
        overwrite: always
        image: restic/restic:0.19.1
        transport: stdio
log:
    format: text
```

**An unknown key is an error, not a value quietly ignored.** A typo fails the command rather than falling back to a default you did not choose:

```text
resolve config: unmarshal config: invalid config: decoding failed due to the following error(s):

'project' has invalid keys: nam
```

Every config error is reported after that same `resolve config: unmarshal config: invalid config: ` prefix, which the examples below leave out. The `docker` and `log` errors are not config errors and are quoted whole.

arcave never rewrites this file on its own; that would clobber a path you set deliberately. `arcave init --override` is the one command that replaces it.

## Precedence

Four sources, highest first:

```text
1.  A changed command-line flag
2.  An ARCAVE_<KEY> environment variable
3.  .arcave/config.yaml
4.  The flag's default
```

Only **bound** flags feed the config. `--project-name`, `--session`, `--config`, `--override`, `--dry-run`, `init --name` and `savepoint create --name` are unbound on purpose: they steer one run rather than describing the project. `init` binds none of its flags: it writes a template, and reads neither the environment nor the existing file.

Every key has its variable, whether or not the file carries it — [Environment variables](environment_variables.md) owns that.

## `project`

The storage tenant every store root is scoped by.

| Key | Type | Default | Description |
|---|---|---|---|
| `project.name` | string | the project directory's name, normalised | The tenant segment of the store path. |

Validated against an allowlist: it starts with `[a-z0-9]` and continues with `[a-z0-9_-]`. The directory name is normalised into that charset — `MyApp` becomes `myapp` — and a name that normalises to nothing is reported rather than guessed at.

The compose project is **not** here. It is named per invocation with `-p/--project-name`, because one project directory may hold several compose projects and a persisted name would pin arcave to one of them.

## `common`

Settings every workflow shares.

| Key | Type | Default | Description |
|---|---|---|---|
| `common.concurrency` | int | `5` | How many units a capture or a restore works on at once — for the compose provider, volumes, writable layers or images. |

```text
common.concurrency must be at least 1, got -1
```

## Provider sections

`docker`, `compose`, `snapshot`, `writable_layers`, `capture` and `backends` are the compose provider's sections: see [Configuration](../providers/compose/configuration.md).

## `storage`

Where savepoint data is written. A tagged union: `type` names the arm, that arm must be present, and any other arm is dropped. Each arm is one backend of [`github.com/greenmaskio/storages`](https://github.com/greenmaskio/storages).

| Key | Type | Default | Description |
|---|---|---|---|
| `storage.type` | string | `directory` | `directory`, `s3`, `azure` or `ssh`. |

### `storage.directory`

| Key | Type | Default | Description |
|---|---|---|---|
| `storage.directory.path` | string | `.arcave/storage` | A local filesystem path. Relative resolves against the project root; absolute is taken verbatim. |

A **relative** path materialises on first use. An **absolute** path must already exist — that asymmetry keeps a typo from quietly growing a fresh tree somewhere unexpected.

### `storage.s3`

An S3-compatible bucket: AWS, MinIO, and the like.

| Key | Type | Default | Description |
|---|---|---|---|
| `storage.s3.bucket` | string | *(required)* | The bucket. It must exist. |
| `storage.s3.prefix` | string | `""` | A key prefix inside the bucket. |
| `storage.s3.region` | string | `""` | The bucket's region. |
| `storage.s3.endpoint` | string | `""` | A non-AWS endpoint, `http://minio:9000`. Must carry no user info or query string. |
| `storage.s3.force_path_style` | bool | `true` | Path-style addressing, which MinIO needs. |
| `storage.s3.access_key_id` | string | `""` | With `secret_access_key`, a static credential. Both empty: the AWS default chain (environment, profile, instance role). |
| `storage.s3.secret_access_key` | string | `""` | **Secret.** |
| `storage.s3.session_token` | string | `""` | **Secret.** |
| `storage.s3.role_arn`, `session_name` | string | `""` | A role to assume. |
| `storage.s3.storage_class` | string | `STANDARD` | The class every object is written with. |
| `storage.s3.sse`, `kms_key_arn`, `bucket_key_enabled` | | `""` | Server-side encryption: `AES256`, `aws:kms` or `aws:kms:dsse`, and the KMS key. |
| `storage.s3.disable_ssl`, `no_verify_ssl`, `cert_file` | | | TLS: plain HTTP, no certificate check, a CA bundle. |
| `storage.s3.max_retries`, `max_part_size`, `concurrency` | int | `3`, 50 MiB, `0` | Request tuning. |

### `storage.azure`

An Azure Blob Storage container.

| Key | Type | Default | Description |
|---|---|---|---|
| `storage.azure.container` | string | *(required)* | The container. It must exist. |
| `storage.azure.storage_account` | string | *(required)* | The account. |
| `storage.azure.prefix` | string | `""` | A blob prefix inside the container. |
| `storage.azure.access_key` | string | `""` | **Secret.** The shared key. |
| `storage.azure.sas_token` | string | `""` | **Secret.** Used when there is no `access_key`; with neither, `DefaultAzureCredential`. |
| `storage.azure.endpoint` | string | `""` | The service URL, path-style: `http://azurite:10000/devstoreaccount1`. Must carry no user info or query string — a SAS token goes in `sas_token`. |
| `storage.azure.endpoint_suffix` | string | `""` | A sovereign cloud's endpoint suffix. |
| `storage.azure.environment_name` | string | `AzurePublicCloud` | A sovereign cloud by name. |
| `storage.azure.max_retries` | int | `3` | Retries after a failed try; negative for none. |

### `storage.ssh`

A directory on an SFTP server.

| Key | Type | Default | Description |
|---|---|---|---|
| `storage.ssh.host` | string | *(required)* | The server. |
| `storage.ssh.port` | int | `22` | |
| `storage.ssh.user` | string | *(required)* | |
| `storage.ssh.password` | string | `""` | **Secret.** One of `password` or `private_key_path` is required. |
| `storage.ssh.private_key_path` | string | `""` | A private key file. |
| `storage.ssh.private_key_passphrase` | string | `""` | **Secret.** Decrypts an encrypted key. |
| `storage.ssh.prefix` | string | `""` | The remote directory; relative resolves against the user's home. |
| `storage.ssh.connect_timeout` | duration | `30s` | Bounds the TCP dial and the SSH handshake. |

The server's host key is **not** verified — arcave warns `ssh storage does not verify the server's host key` — so use `ssh` on a network you trust.

```text
storage.ssh needs password or private_key_path
storage.ssh.private_key_passphrase needs private_key_path
storage.ssh.connect_timeout must not be negative, got -1s
```

### Layout and reachability

The path or prefix you configure is not the path arcave writes to. Every store is rooted under a static `arcave` segment, and the full layout is in [Storage layout](../internals/storage_layout.md):

```text
<path or prefix>/arcave/projects/<project>/sessions/<session>/compose/<compose-project>/
```

That segment is not configurable, and it is what bounds every write and every delete arcave makes: point the path at `/etc` and arcave operates in `/etc/arcave`. Every segment below it is checked against an allowlist, because a list of what a path segment must *not* be is never provably complete.

Every command that opens the store reaches it first — a `HEAD` on the bucket, a property read on the container, an SFTP session — so a wrong endpoint or a refused credential fails before anything is stopped.

```text
storage.type is "s3" but no storage.s3 section is present
storage.s3.bucket is required
storage.s3.endpoint must not carry user info; set the credential fields instead
storage.azure.endpoint must not carry a query string; put a SAS token in storage.azure.sas_token
unsupported storage.type "gcs" (supported: directory, s3, azure, ssh)
```

### Credentials

Keep a secret out of the file by naming its environment variable — see [Interpolation](#interpolation). `arcave init` never writes one: it writes a template of the defaults and `--name`, with the `directory` storage, so a credential reaches the file only when you put it there.

## `encryption`

Encrypts everything arcave writes to the store, on the host, before it leaves it: records, everything the provider stores, and session locks alike. Off by default.

| Key | Type | Default | Description |
|---|---|---|---|
| `encryption.enabled` | bool | `false` | Encrypt the store. |
| `encryption.key` | string | `""` | **Secret.** The [age](https://age-encryption.org) secret key every object is encrypted to: `AGE-SECRET-KEY-PQ-1…` as `age-keygen` makes it, or an older `AGE-SECRET-KEY-1…`. Read from `ARCAVE_ENCRYPTION_KEY` in any project, file or no file. An encrypted store refuses to open without it; a plain one ignores it. |

```yaml
encryption:
  enabled: true
```

```shell
age-keygen -o key.txt
export ARCAVE_ENCRYPTION_KEY="$(grep AGE-SECRET-KEY key.txt)"
```

To encrypt a store: make a key with `age-keygen`, export it as `ARCAVE_ENCRYPTION_KEY`, and set `encryption.enabled: true` in `.arcave/config.yaml`. [`arcave init`](cli/init.md) writes no `encryption` section; the key stays in the environment, which beats a `key:` line in the file.

**The key is yours; arcave keeps no copy of it.** The store holds only its public half, in `projects/<project>/encryption.json`, which the first encrypted command that writes to the store puts there — a reading one, `status` or `savepoint list` say, never does. Every host sharing the store needs the same key. Each arcave project is encrypted to one key; every session and compose project of it shares it, so a fork copies encrypted objects as they are.

**A store keeps the key it was first written with.** Switching an X25519 store to a post-quantum key is a different key, refused; there is no re-encryption. A post-quantum key adds about 1.6 KiB to every stored object.

**Lose the key and the store is lost**, as with age and restic. There is no recovery key. Every object is a standard age file, so `age -d -i` decrypts one by hand with the key.

**Encryption starts on an empty arcave project.** arcave encrypts nothing in place, so an arcave project that already holds data written without encryption is refused under `encryption.enabled: true`, by every command, and nothing is written to it — see [the troubleshooting page](troubleshooting.md#turning-encryption-on-for-a-project-with-data). Start an encrypted one under another `project.name`, or at another storage location. Every other mismatch is refused before anything is stopped too:

* `the arcave project holds data written without encryption`
* `invalid store key`
* `the store is encrypted to another key`
* `the store is encrypted`

What encryption hides, and what it does not, is in [Encryption hides contents, not shape](../concepts/storage.md#encryption-hides-contents-not-shape).

## Interpolation

Any string value may name an environment variable, expanded when the config is read:

| Form | Expands to |
|---|---|
| `${VAR}`, `$VAR` | The variable's value. **Unset is an error**, never an empty string. |
| `${VAR:offset}`, `${VAR:offset:length}` | A substring of the value. Unset is an error. |
| `${VAR:-default}` | The value, or `default` when unset or empty. `${VAR:-}` says "empty" explicitly. |
| `${VAR-default}` | The value, or `default` when unset. |
| `${VAR?message}` | The value; unset fails with `message`. |
| `$$` | A literal `$`. |

```yaml
storage:
  type: s3
  s3:
    bucket: savepoints
    access_key_id: AKIAEXAMPLE
    secret_access_key: ${AWS_SECRET_ACCESS_KEY}
```

An unset variable fails the command:

Error: `environment variable … is not set`

A value with a `$` that is not a reference — a password like `pa$word` — is written `pa$$word`. That holds wherever the value comes from: an `ARCAVE_*` variable or a flag is interpolated the same way as the file, so `ARCAVE_STORAGE_SSH_PASSWORD='pa$$word'`.

## `rollback`

| Key | Type | Default | Description |
|---|---|---|---|
| `rollback.safety_snapshot` | bool | `true` | Whether a rollback of a running environment takes a safety snapshot first. `false` takes none: it is faster, but what the environment held is gone for good, nothing can undo the rollback, and after a failure the project stays as it is, and refused, until the same rollback is run again. `--no-safety-snapshot` and `--safety-snapshot` override it per command, the `safety_snapshot` argument of the MCP tool per call. |

## `gc`

| Key | Type | Default | Description |
|---|---|---|---|
| `gc.safety_snapshots.retain_recent` | int | `1` | How many of a compose project's newest safety snapshots [`arcave gc`](cli/gc.md) keeps. `0` deletes every one. A negative value is refused. |

The policy is carried out only by a run of `arcave gc`, and nothing runs that for you: run it periodically, or right after a rollback. Until then every rollback leaves one more.

```text
gc.safety_snapshots.retain_recent must not be negative, got -1
```

## `log`

| Key | Flag | Default | Description |
|---|---|---|---|
| `log.level` | `--log-level` | `warn` above the live tree, else `info` | `debug`, `info` or `warn`. Unset unless you set it: `arcave init` writes none. |
| `log.format` | `--log-format` | `text` | `text` or `json`. |

Both are checked when a command starts, and an unknown value fails it rather than silencing the log:

```text
set log level: get logger: log level trace: unknown log level
set log level: get logger: log format yaml: unknown log format
```

Logs go to stderr; results go to stdout — as JSON when stdout is a pipe or `--format json` asks, as text on a terminal (see [Output](output.md#result-format)). `--log-format json` makes the whole stderr stream machine-readable, which is what a CI job or an agent wants.

## Next step

[Environment variables](environment_variables.md) — the `ARCAVE_<KEY>` variable every key has, and the variables that are not config keys.
