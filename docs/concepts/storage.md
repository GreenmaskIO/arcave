---
title: Storage and encryption
description: The store where savepoint data lives — a directory, S3, Azure or SFTP — the static arcave segment it is rooted under, and what encryption hides and does not.
keywords: [arcave store, storage, encryption, s3, azure, sftp]
---

# Storage and encryption

The **store** is where savepoint data lives, rooted at:

```text
<storage path or prefix>/arcave/projects/<arcave-project>/sessions/<session>/compose/<compose-project>/
```

The storage path or prefix is the configured backend's — a local directory, an S3 bucket, an Azure container or an SFTP server. The `arcave` segment is static and not configurable: it bounds every write and every delete arcave performs to a directory it owns.

`.arcave/config.yaml` is the one file arcave reads through the operating system rather than through the store — it is what says where the store points, so it cannot live inside it.

## Limits

### Encryption hides contents, not shape

[`encryption`](../reference/configuration.md#encryption) keeps whoever reads the store — the provider, a leaked read-only bucket key, a shared SFTP account — from reading or silently altering any object. It does not hide:

- **Names**: savepoint and session ids, compose project names, and the names the provider gives what it stores — the compose provider's are in [Encryption](../providers/compose/internals.md#encryption).
- **Shape**: object sizes, give or take the encryption overhead, and how many objects there are and when they were written.
- **Anything from whoever can write**: they can delete objects, or put one encrypted object under another's name.
- **The host**: the key in `.arcave/config.yaml` when it is written there literally, the process environment, and what the provider puts back on the daemon — see [Encryption](../providers/compose/internals.md#encryption).

A lost key cannot be recovered, and an unencrypted arcave project is not encrypted in place: switching encryption on over one that holds data is refused, by reading and writing commands alike, and leaves it as it was. Encryption starts on an empty arcave project; moving savepoints across is [by hand](../reference/troubleshooting.md#turning-encryption-on-for-a-project-with-data).

### SFTP storage does not check host keys

The `ssh` storage doesn't verify the server's host key. Use it only on a network you trust.

## Reference

* [`storage`](../reference/configuration.md#storage), [`encryption`](../reference/configuration.md#encryption) — the config keys.
* [Storage layout](../internals/storage_layout.md) — every segment of the store path.
