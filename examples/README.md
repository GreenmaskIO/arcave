# Examples

Each directory is one runnable scenario with its own README. New to arcave? Start with `getting-started`.

| Directory | What it shows | Walkthrough |
|---|---|---|
| [`getting-started`](getting-started) | One PostgreSQL in one compose file: a savepoint, a dropped table, a rollback | [Getting started](../docs/getting_started.md) |
| [`quickstart`](quickstart) | Savepoint and rollback of PostgreSQL, Redis and MinIO behind a small web app that shows their data, on the `cdc` backend | its own [README](quickstart/README.md) |
| [`migration-testing`](migration-testing) | A MySQL migration that stops halfway on real data; roll back and retry from the same state | [Migration testing](../docs/use_cases/migration_testing.md) |
| [`stateless-services`](stateless-services) | Roll back the environment (PostgreSQL, Kafka) while the services beside it change revision by revision | [Stateless services](../docs/use_cases/stateless_services.md) |
| [`prod-like-data`](prod-like-data) | Prepare an environment once from anonymized, subset MusicBrainz data, save it, reuse it | [Prod-like data](../docs/use_cases/prod_like_data.md) |
| [`agent-sandbox`](agent-sandbox) | An AI agent in a Docker Sandbox saves and rolls back its host-side environment through arcave's MCP tools; builds on `stateless-services` | [Agent sandbox](../docs/use_cases/agent_sandbox.md) |
| [`session-per-branch`](session-per-branch) | A session per git branch: two feature branches with a migration each, and a MySQL that comes back as each branch left it; reuses the image of `migration-testing` | [A session per git branch](../docs/use_cases/session_per_branch.md) |

`quickstart/tapes` records the docs' terminal videos (`make demo-media`); it is not part of any example.
