---
title: Prod-like data
description: Get an anonymized subset of production data into a Docker Compose environment once with Greenmask, save it as a savepoint, and reuse it for every migration, demo and agent run — step by step on MusicBrainz, with the output of every command.
keywords: [production-like data, anonymized data, data anonymization, synthetic data, test data management, subset, greenmask, postgresql, musicbrainz, savepoint, rollback, session, docker compose]
---

# Prod-like data

Put an anonymized subset of a real PostgreSQL database into a Docker Compose environment, save it once, and start
every piece of work from that copy. You take the dump with Greenmask, restore it, save it as a savepoint with arcave,
then break the data with a migration and roll it back.

Migrations, demos and agents fail on real data in ways an empty schema never shows, and production data cannot leave
production. [Greenmask](/docs/greenmask) is a dump and restore tool for PostgreSQL that subsets and anonymizes the
data on the way out. The example runs on MusicBrainz, and the page shows the output of every command.

![Set up the data once, start from it every time. Once: Greenmask takes a small slice of the 4 GB production database and hides the personal data in it; only that anonymized 76.6 MiB dump leaves production. It is loaded into your dev database — 600 MB, 15% of production, all anonymized — and saved as savepoint v1.0. Every time: your feature, a demo and an AI agent each start from v1.0; when a migration breaks the data, you roll back to v1.0, with no new dump and no reload.](../assets/prod-like-data-on-light.svg)

There are two compose projects. `source` plays production: it holds the source database and is not an arcave
project. `dev` is your dev database, the environment arcave saves. Only the anonymized dump crosses from one to the
other, so neither the dumps nor the savepoints have any tie to the source data.

| What | Where |
|---|---|
| Source database | `source/`, service `db` — the data is in the image |
| Greenmask | a tool container, run from `source/` to dump and from `dev/` to restore |
| Anonymized dump | `dumps/` on your disk |
| Your environment | `dev/`, service `db`, volume `pgdata` |
| Savepoints | `dev/.arcave/storage` |

Every command block below is titled with who acts and where: `Greenmask · source/` is a Greenmask command run from
`source/`.

## Prerequisites

* Docker 25+ with Compose — [Desktop](https://docs.docker.com/desktop/) or
  [Engine](https://docs.docker.com/engine/install/). PostgreSQL and Greenmask run in containers.
* [arcave](../installation.md).
* About 10 GB of disk.

The example is [`examples/prod-like-data`](https://github.com/GreenmaskIO/arcave/tree/main/examples/prod-like-data) in the
arcave repository:

```shell
git clone https://github.com/GreenmaskIO/arcave
cd arcave/examples/prod-like-data
```

## Part 1. Prepare the data

What you get: an anonymized dump of a MusicBrainz subset in `dumps/` — about 8 thousand of its 262 thousand artists,
76.6 MiB compressed, taken from a 3.6 GB database with Greenmask.

<video src={require('../assets/demo/prod-like-dump.mp4').default} muted playsInline controls preload="metadata" width="100%" />

### 1.1 Start the source database

`source` stands in for production: a pinned MusicBrainz sample, already loaded into PostgreSQL 19. The data is in the
image, so there is no volume and nothing to load.

```shell title="Docker Compose · source/"
cd source
docker compose up -d --wait
```

```shell title="PostgreSQL · source/"
docker compose exec db psql -U musicbrainz -d musicbrainz_db \
  -c 'select count(*) as artists from musicbrainz.artist'
```

```text title="stdout"
 artists 
---------
  261769
(1 row)
```

That is more than an environment needs, and its `editor` table holds the nicknames of real people.

### 1.2 Get Greenmask ready

Greenmask runs from a container. The example builds its image: the Greenmask release with the PostgreSQL 19 clients
added.

{/* TODO: drop the build line, and examples/prod-like-data/greenmask-pg19, once a Greenmask release ships the PostgreSQL 19 clients. */}

```shell title="Docker Compose · source/"
docker compose build greenmask
alias greenmask='docker compose run --rm --quiet greenmask'
```

The alias runs that container in the compose project of the directory you are in, so from here on `greenmask …` is a
Greenmask command: in `source/` it is configured to dump, in `dev/` to restore. It lasts as long as this terminal; in
a new one, define it again.

### 1.3 Configure the subset and the anonymization

Greenmask takes its instructions from `source/greenmask/dump.yml`, mounted into its container. Two pieces of it
matter here. The subset is one condition that keeps the artists of the Nordic countries; Greenmask follows the
foreign keys and keeps only the rows that refer to them:

```yaml title="source/greenmask/dump.yml"
- schema: musicbrainz
  name: artist
  subset_conds:
    - >-
      musicbrainz.artist.area IN (
        SELECT area FROM musicbrainz.iso_3166_1
        WHERE code IN ('SE','NO','FI','DK','IS'))
```

The transformers anonymize the editors' nicknames and sign-up dates:

```yaml title="source/greenmask/dump.yml"
- schema: musicbrainz
  name: editor
  transformers:
    - name: RandomString
      params:
        column: name
        min_length: 12
        max_length: 12
        symbols: "abcdefghijklmnopqrstuvwxyz0123456789"
        engine: hash
    # sign-up date: random, but before the e-mail confirmation,
    # or before the last update when there is none
    - name: RandomDate
      when: "record.email_confirm_date != null"
      params:
        column: member_since
        min: "2000-01-01 00:00:00+00"
        engine: hash
      dynamic_params: {max: {column: email_confirm_date}}
    - name: RandomDate
      when: "record.email_confirm_date == null"
      params:
        column: member_since
        min: "2000-01-01 00:00:00+00"
        engine: hash
      dynamic_params: {max: {column: last_updated}}
```

With `engine: hash` the same input always gives the same value, so every dump gives an editor the same nickname and
date. The rest is in the
[whole file](https://raw.githubusercontent.com/GreenmaskIO/arcave/main/examples/prod-like-data/source/greenmask/dump.yml)
and the [Greenmask documentation](/docs/greenmask).

### 1.4 Validate

Before dumping, look at what the transformers will do. `validate` runs them on three rows of `editor`.

```shell title="Greenmask · source/"
greenmask validate --data --diff --transformed-only \
  --table musicbrainz.editor --rows-limit 3 --table-format horizontal
```

```text title="stdout"
"musicbrainz"."editor"
+-----------+--------+--------------+-------------------------------+
| %LINENUM% |   ID   |     NAME     |         MEMBER SINCE          |
+-----------+--------+--------------+-------------------------------+
| 0         | 153545 | Lotheric     | 2005-10-06 23:42:44.458335+00 |
+           +--------+--------------+-------------------------------+
|           | 153545 | 4i8hia7zdt9e | 2001-01-06 16:48:32.442207Z   |
+-----------+--------+--------------+-------------------------------+
| 1         | 192108 | mudcrow      | 2006-01-14 19:22:00.203398+00 |
+           +--------+--------------+-------------------------------+
|           | 192108 | k9zfgb2iskaj | 2007-09-30 01:17:44.748389Z   |
+-----------+--------+--------------+-------------------------------+
| 2         | 220921 | soda0289     | 2006-04-23 23:08:15.983579+00 |
+           +--------+--------------+-------------------------------+
|           | 220921 | fcuks0xnx66d | 2002-10-18 03:29:20.324887Z   |
+-----------+--------+--------------+-------------------------------+
```

Each editor is there twice: the original row, and under it the row that goes into the dump. Nothing is written yet:
`validate` reads the database and writes no dump.

### 1.5 Dump

`dump` reads the source database and writes the subset, anonymized, into `dumps/`. It takes under half a minute and
prints nothing when it succeeds; `list-dumps` shows the result.

```shell title="Greenmask · source/"
greenmask dump
greenmask list-dumps
```

```text title="stdout"
+---------------+----------------------+----------------+-----------+-----------------+----------+-------------+--------+-------------+
|      ID       |         DATE         |    DATABASE    |   SIZE    | COMPRESSED SIZE | DURATION | TRANSFORMED | STATUS | DESCRIPTION |
+---------------+----------------------+----------------+-----------+-----------------+----------+-------------+--------+-------------+
| 1796301446741 | 2026-12-03T12:37:27Z | musicbrainz_db | 276.5 MiB | 76.6 MiB        | 00:00:15 | true        | done   |             |
+---------------+----------------------+----------------+-----------+-----------------+----------+-------------+--------+-------------+
```

The dump is a directory in `dumps/`, named by its ID. Nothing after this step reads the source database.

## Part 2. Save the baseline

What you get: `dev` restored from that dump and saved as `v1.0` in the `baseline` session, the version every piece of
work starts from.

:::tip[The data is already there?]
If your environment already holds the data, go straight to [step 2.3](#23-save-v10); see
[Data from another tool](#data-from-another-tool).
:::

<video src={require('../assets/demo/prod-like-baseline.mp4').default} muted playsInline controls preload="metadata" width="100%" />

### 2.1 Start an empty database

`dev` is the second compose project: PostgreSQL 19 with an empty database on the volume `pgdata`.

```shell title="Docker Compose · dev/"
cd ../dev
docker compose up -d --wait
```

```shell title="PostgreSQL · dev/"
docker compose exec db psql -U musicbrainz -c '\dn'
```

```text title="stdout"
      List of schemas
  Name  |       Owner       
--------+-------------------
 public | pg_database_owner
(1 row)
```

There is no `musicbrainz` schema yet.

### 2.2 Restore

In `dev/` the same `greenmask` command reads `dev/greenmask/restore.yml`, which points at this database.
`restore latest` replays the newest dump in `dumps/` into it.

```shell title="Greenmask · dev/"
greenmask restore latest
```

```text title="stderr"
2026-12-03T12:37:47Z INF restoring dump dumpId=1796301446741
```

That is the ID from step 1.5. The data is now in the volume `pgdata`:

```shell title="PostgreSQL · dev/"
docker compose exec db psql -U musicbrainz -c '
  select (select count(*) from musicbrainz.artist) as artists,
         (select count(*) from musicbrainz.artist_alias) as aliases'
```

```text title="stdout"
 artists | aliases 
---------+---------
    7816 |    4817
(1 row)
```

The database is a sixth of the 3.6 GB one it came from:

```shell title="PostgreSQL · dev/"
docker compose exec db psql -U musicbrainz \
  -c 'select pg_size_pretty(pg_database_size(current_database())) as size'
```

```text title="stdout"
  size  
--------
 591 MB
(1 row)
```

The three editors from step 1.4 carry the values `validate` printed:

```shell title="PostgreSQL · dev/"
docker compose exec db psql -U musicbrainz -c '
  select id, name, member_since from musicbrainz.editor
  where id in (153545, 192108, 220921) order by id'
```

```text title="stdout"
   id   |     name     |         member_since          
--------+--------------+-------------------------------
 153545 | 4i8hia7zdt9e | 2001-01-06 16:48:32.442207+00
 192108 | k9zfgb2iskaj | 2007-09-30 01:17:44.748389+00
 220921 | fcuks0xnx66d | 2002-10-18 03:29:20.324887+00
(3 rows)
```

### 2.3 Save v1.0

Greenmask's work ends here and arcave's begins. `init` creates the arcave project in `dev/`, with its store in
`dev/.arcave/storage`; `savepoint create` saves the environment into it. The `export` names the compose project
once, so the arcave commands below need no `-p`.

```shell title="arcave · dev/"
arcave init
export ARCAVE_COMPOSE_PROJECT_NAME=musicbrainz-dev
arcave savepoint create v1.0
```

```text title="stdout"
Savepoint v1.0 · 01a23be9-4bc3-7b33-bcd2-1f5ebc813028 · 14:37:54 · stored 332 MB
            count    size  stored
  volumes       1  1.1 GB  332 MB

Warnings (2)
  ! db-1: writable layer left out by arcave.writable-layer.capture=false on service db, a rollback creates it fresh from its image
  ! db: image postgres:19 left out by arcave.image.capture=false on service db

  roll back:  arcave -p musicbrainz-dev rollback v1.0
```

`v1.0` holds the database volume: 1.1 GB, the 591 MB database plus PostgreSQL's write-ahead log. The warnings list what
was left out, and the [label](../providers/compose/capture_labels.md) that did it: the database keeps nothing in its
container filesystem, and `postgres:19` is pulled from Docker Hub. From here on, the environment comes up from `v1.0`,
not from the dump.

## Part 3. Work in a session

What you get: the environment brought up from `v1.0` in a session forked from `baseline`, a migration that breaks its
data and a rollback that brings it back; `v1.0` stays as it was.

<video src={require('../assets/demo/prod-like-session.mp4').default} muted playsInline controls preload="metadata" width="100%" />

### 3.1 Take the environment down

To see the environment come up from the savepoint alone, take it down first. `docker compose up` brought it up, not
arcave, so `down` takes `--force`.

```shell title="arcave · dev/"
arcave down --force
```

```text title="stdout"
Took down musicbrainz-dev
  dropped   1 container, 1 volume, 1 network

Warnings (1)
  ! forced: whose environment it was was not checked
```

The volume is gone, and the data is safe in `v1.0`.

### 3.2 Start a session from v1.0

Work happens in a [session](../concepts/sessions.md) forked from `baseline`, so its savepoints and safety snapshots
stay in it and never reach `v1.0`. `session set` makes it the current one: the commands that follow work in it.

```shell title="arcave · dev/"
arcave session create --from=baseline --name=feat/search-hints
arcave session set feat/search-hints
arcave up v1.0
```

```text title="stdout"
Session feat/search-hints · 01a23be9-7715-7407-ae3b-98209c04069c · from 00000000-0000-0000-0000-000000000001
Session feat/search-hints · 01a23be9-7715-7407-ae3b-98209c04069c · from 00000000-0000-0000-0000-000000000001
Up from v1.0 · 01a23be9-4bc3-7b33-bcd2-1f5ebc813028 · 2026-12-03 14:37:54
  volumes   1
```

```shell title="arcave · dev/"
arcave session list
```

```text title="stdout"
  NAME               ID                                    CREATED           SAVEPOINTS  SIZE    COMPOSE PROJECTS
* feat/search-hints  01a23be9-7715-7407-ae3b-98209c04069c  2026-12-03 14:38  1           332 MB  musicbrainz-dev
  baseline           00000000-0000-0000-0000-000000000001  -                 1           332 MB  musicbrainz-dev
```

The fork is a copy: `feat/search-hints`, marked current, holds its own `v1.0`.

### 3.3 Break it

Save the state before the migration:

```shell title="arcave · dev/"
arcave savepoint create before-migration
```

```text title="stdout"
Savepoint before-migration · 01a23be9-a3b3-7bb8-9402-6ffbddad4eee · 14:38:17 · stored 413 KB
            count    size  stored
  volumes       1  1.1 GB  413 KB

Warnings (2)
  ! db-1: writable layer left out by arcave.writable-layer.capture=false on service db, a rollback creates it fresh from its image
  ! db: image postgres:19 left out by arcave.image.capture=false on service db

  roll back:  arcave -p musicbrainz-dev rollback before-migration
```

It stores 413 KB: only what changed since `v1.0`.

The migration in `dev/migrations/` means to drop the search-hint aliases and has lost its `WHERE`:

```sql title="dev/migrations/001_drop_search_hint_aliases.sql"
-- Search hints (alias type 3) move to the new search index: drop them from artist_alias.
DELETE FROM musicbrainz.artist_alias;
```

It runs without an error:

```shell title="PostgreSQL · dev/"
docker compose exec -T db psql -U musicbrainz \
  < migrations/001_drop_search_hint_aliases.sql
docker compose exec db psql -U musicbrainz \
  -c 'select count(*) as aliases from musicbrainz.artist_alias'
```

```text title="stdout"
DELETE 4817
 aliases 
---------
       0
(1 row)
```

Every alias is gone, not the 464 search hints.

### 3.4 Roll back

```shell title="arcave · dev/"
arcave rollback before-migration
```

```text title="stdout"
Rolled back to before-migration · 01a23be9-a3b3-7bb8-9402-6ffbddad4eee · 2026-12-03 14:38:17
  volumes   1
  safety    taken

  undo it:  arcave -p musicbrainz-dev rollback 01a23be9-b9b4-7dfa-8dc9-b18952291e8d
```

```shell title="PostgreSQL · dev/"
docker compose exec db psql -U musicbrainz \
  -c 'select count(*) as aliases from musicbrainz.artist_alias'
```

```text title="stdout"
 aliases 
---------
    4817
(1 row)
```

The database is back where it was before the migration. A rollback returns the environment's state, not your code:
the migration file is untouched in `migrations/`. Add the `WHERE type = 3`, and run it again.

The `undo it` line returns to the broken state, should you need to show it to someone.

### 3.5 Clean up

```shell title="arcave · dev/"
arcave down
arcave session unset
arcave session remove feat/search-hints
arcave session remove --force baseline
```

```text title="stdout"
Took down musicbrainz-dev
  deployed  before-migration (01a23be9-a3b3-7bb8-9402-6ffbddad4eee) · session feat/search-hints
  dropped   1 container, 1 volume, 1 network
Session baseline · 00000000-0000-0000-0000-000000000001
Removed session 01a23be9-7715-7407-ae3b-98209c04069c · freed 333 MB
Removed session 00000000-0000-0000-0000-000000000001 · freed 332 MB
```

`session unset` returns to `baseline`. `session remove` frees the savepoints' data; `--force` empties `baseline`,
which always exists. The source database goes last:

```shell title="Docker Compose · source/"
cd ../source
docker compose down -v
```

The dump in `dumps/` and the images stay; delete them yourself if you need the space.

## In CI, before a test run or a demo

`v1.0` is also the reset. Where the environment runs, roll back to it before the suite or the demo, not after: a
suite that crashed cannot skip the cleanup, and what a failed run left is still there to look at.

```shell title="arcave · dev/"
arcave rollback v1.0
./run-suite.sh
```

A CI runner or a new machine that shares the store has nothing to roll back. There `arcave up v1.0` builds the
environment from the savepoint, as in [step 3.2](#32-start-a-session-from-v10); it refuses while the daemon holds any
container or volume of the compose project.

Retention rules do not know that `v1.0` matters: `savepoint remove --retain-recent 5` deletes it once five newer
savepoints stand in its session. Work in a session forked from `baseline`, as this page does, and no rule run there
reaches the `v1.0` in `baseline`; see [Pruning savepoints](../concepts/pruning_savepoints.md).

## When a new dump arrives

Savepoints in `baseline` are versions of the environment. Run `greenmask dump` in `source/` again: the new dump lands
beside the old one in `dumps/`, and `restore latest` takes the newest. Restore it into a fresh environment, as in
steps [2.1](#21-start-an-empty-database) and [2.2](#22-restore), and save it as `v2.0` beside `v1.0`. A session
forked earlier keeps the version it started from.

## Data from another tool

arcave does not care how the data got there. An anonymized dump from another tool, a MySQL or MongoDB restore, a seed
script that generates realistic volumes, files copied into a MinIO bucket — once the environment holds the state you
want, `arcave savepoint create` saves it the same way, and everything from [step 2.3](#23-save-v10) on is unchanged.

Nor does `dev` have to be a development environment: a pre-production environment, a CI environment, or one that
lives only long enough to take the baseline is saved the same way. The services that use it can stay out of it, in
a compose project of their own: see [Rolling back data, not code](stateless_services.md).
