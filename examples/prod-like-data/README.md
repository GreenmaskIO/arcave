# arcave on prod-like MusicBrainz data

Prepare an environment from anonymized, subset data once, save it with arcave, and reuse it. The walkthrough, with
the output of every command, is [Prod-like data](https://www.greenmask.io/docs/arcave/use_cases/prod_like_data?utm_source=github&utm_medium=repo&utm_campaign=oss).

| What | Where |
|---|---|
| Original database | `source/` (`musicbrainz-source`), service `db` — the pinned MusicBrainz sample, preloaded into PostgreSQL 19 (`source/.env`); the data is in the image |
| Greenmask | service `greenmask` in both projects, a tool `up` leaves out: in `source/` it reads `greenmask/dump.yml`, in `dev/` `greenmask/restore.yml` |
| Anonymized dump | `dumps/` |
| The environment arcave saves | `dev/` (`musicbrainz-dev`), service `db`, volume `pgdata` |
| Savepoints | `dev/.arcave/storage` |

Needs Docker 25+, arcave, and about 10 GB of disk.

```shell
# TODO: the build goes once Greenmask ships the PostgreSQL 19 clients
docker compose -f source/compose.yaml build greenmask
alias greenmask='docker compose run --rm --quiet greenmask'
```

## Prepare the data

```shell
cd source
docker compose up -d --wait
greenmask validate --data --diff --transformed-only \
  --table musicbrainz.editor --rows-limit 3 --table-format horizontal
greenmask dump             # under half a minute
greenmask list-dumps
```

## Save the baseline

```shell
cd ../dev
docker compose up -d --wait
greenmask restore latest
arcave init
arcave -p musicbrainz-dev savepoint create v1.0
```

## The migration

`dev/migrations/001_drop_search_hint_aliases.sql` means to drop the search-hint aliases and drops every alias:

```shell
docker compose exec -T db psql -U musicbrainz \
  < migrations/001_drop_search_hint_aliases.sql
```

## Clean up

```shell
arcave -p musicbrainz-dev down      # add --session <name> for the session it runs from
arcave session remove <name> && arcave session remove --force baseline
cd ../source && docker compose down -v
```

`dumps/` keeps the dumps: `greenmask dump` adds a new one beside the old, and `restore latest` takes the newest.

## Notes

The sample comes from [`ghcr.io/jinahya/musicbrainz-sample-db`](https://github.com/jinahya/musicbrainz-sample-db-docker),
an unofficial image of the official [sample dump](https://metabrainz.org/datasets) (data: MetaBrainz Foundation,
CC BY-NC-SA 3.0 US). For a newer sample, change the tag in `source/.env`.

`greenmask-pg19/` is a stopgap: the Greenmask image has PostgreSQL clients up to 18, so the example builds it with
`postgresql-client-19` added. Its entrypoint also drops one warning Greenmask repeats on this database,
`unable to register domain type … Name=earth`; everything else Greenmask prints passes through. TODO: drop the image and the build line once a
Greenmask release ships the 19 clients.
