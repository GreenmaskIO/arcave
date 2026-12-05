---
title: Docker Compose provider
description: The compose provider — how arcave works on a Docker Compose project, what it takes for the environment, and what it does at each stage of a savepoint and a rollback.
keywords: [arcave compose provider, docker compose, environment, savepoint flow, rollback flow, docker api]
---

# Docker Compose provider

arcave works on a Docker Compose project through its compose provider: the part that reads the project off the daemon, captures it and rebuilds it. It does not install an agent, patch a filesystem, or ask for a copy-on-write volume driver. It stops the project, moves the bytes through the Docker API, and starts the project again.

## The environment

The compose provider's environment is a compose project, as `docker compose ls` names it: `-p/--project-name` or `ARCAVE_COMPOSE_PROJECT_NAME` names it — see [Naming the project](configuration.md#naming-the-project). It reads the running project from the daemon and never opens a compose file — see [A compose project the Docker daemon knows](requirements.md#a-compose-project-the-docker-daemon-knows).

## The savepoint flow

What the compose provider does at each stage of [the savepoint flow](../../internals/how_it_works.md#the-savepoint-flow):

| Stage | What the compose provider does | |
|---|---|---|
| inspect | Read the running project from the daemon, check the Docker version | [Requirements](requirements.md) |
| plan | Resolve the capture labels and render the compose spec | [Capture labels](capture_labels.md) |
| hold | Stop the services | [Capture modes](capture_modes.md) |
| capture | Capture every volume; store each image; commit each container's writable layer; write `project.yaml` — the project's compose spec | [What a savepoint holds](what_a_savepoint_holds.md) |
| release | Start the services and wait for health checks | [Capture modes](capture_modes.md) |

Inspect and plan run **while the project is still up**: a Docker older than 25, a bad label or a spec arcave cannot render fails without stopping anything. A project with no containers — never started, or taken down with `docker compose down` — has nothing to capture, and `savepoint create` refuses it.

## The rollback flow

A rollback rebuilds the project the savepoint recorded, not the one that is running; [Rollback and deployment](rollback_and_deployment.md) has what that means for each part. What the compose provider does at each stage of [the rollback flow](../../internals/how_it_works.md#the-rollback-flow):

| Stage | What the compose provider does |
|---|---|
| prepare | Read the running project from the daemon, check the Docker version; build both backend sets — the savepoint's and the live one; load and parse the savepoint's compose spec; load the stored writable layers into the daemon |
| safety snapshot | Stop the services and capture what the rollback overwrites, always with `stop`, whatever the labels or the config say; the services are not started again before the teardown |
| teardown | Remove containers and networks — volumes are kept |
| build | Create the project from the spec, on the restored layers; rebuild each further replica on its own layer, under its recorded number |
| restore | Restore every volume |
| start | Start the services and wait for health checks |
| reap | Remove the anonymous volumes the teardown orphaned |

Prepare runs **while the project is still up**, and that is the point of it:

* A backend that cannot be constructed — a missing volume, an unreachable store — fails while the project is still running.
* A savepoint whose compose spec will not load fails before anything is torn down: a rollback that cannot say what to rebuild must not destroy what is there.
* An image archive the daemon will not accept fails there too, and so does a service whose image no registry serves and the daemon no longer has.

## Next step

[Requirements](requirements.md) — what the compose provider needs to run.
