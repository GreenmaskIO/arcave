---
title: Docker Compose provider
description: The compose provider — how arcave works on a Docker Compose project, what it takes for the environment, and what it does at each stage of a savepoint and a rollback.
keywords: [arcave compose provider, docker compose, environment, savepoint flow, rollback flow, docker api]
---

# Docker Compose provider

arcave works on a Docker Compose project through its compose provider: the part that reads the project off the daemon, captures it and rebuilds it. It does not install an agent, patch a filesystem, or ask for a copy-on-write volume driver. It stops the project, moves the bytes through the Docker API, and starts the project again.

## The environment

The compose provider's environment is a compose project, as `docker compose ls` names it: `-p/--project-name` or `ARCAVE_COMPOSE_PROJECT_NAME` names it — see [Naming the project](configuration.md#naming-the-project). It reads the running project from the daemon and never opens a compose file — see [A compose project the Docker daemon knows](requirements.md#a-compose-project-the-docker-daemon-knows).

## What a compose project is made of, and what a savepoint takes

A compose project is services; a service is one or more replicas, each a container. A container is an image, a writable layer over it, and the volumes mounted into it. A savepoint takes each of those parts its own way, plus the spec that ties them together.

```mermaid
flowchart LR
    subgraph project["Compose project, as it runs"]
        direction TB
        subgraph replica["A replica of a service: one container"]
            direction TB
            image["Image<br/>what the service's image: names"]
            layer["Writable layer<br/>what the container wrote past its mounts"]
        end
        anon[("Anonymous volume<br/>one per replica")]
        named[("Named volume<br/>one, whichever services mount it")]
        bind[("Bind mount<br/>a host path")]
        spec["Services, networks, settings<br/>as the daemon reports them"]
    end
    subgraph savepoint["Savepoint"]
        direction TB
        sVolumes["Volumes<br/>fullcopy: one archive each<br/>cdc: only the changed chunks"]
        sLayers["Writable layers<br/>committed, shared data stored once"]
        sImages["Images<br/>stored once for every savepoint"]
        sSpec["project.yaml<br/>the compose spec"]
    end
    named --> sVolumes
    bind --> sVolumes
    anon --> sVolumes
    layer --> sLayers
    image --> sImages
    spec --> sSpec
```

| Part | How it is captured | |
|---|---|---|
| Volumes: named, bind, anonymous | By a volume backend: `fullcopy` writes one archive per volume per savepoint, `cdc` only the chunks that changed since the last one | [Volume backends](backends.md) |
| Writable layer | Committed as an image, per replica; the data every savepoint shares is stored once | [Images and container layers](images_and_layers.md) |
| Image | One copy of each distinct image, for every savepoint and replica that uses it | [Images and container layers](images_and_layers.md) |
| Compose spec | Rendered from the running project into `project.yaml`; a rollback rebuilds the project from it | [Rollback and deployment](rollback_and_deployment.md) |

[What a savepoint holds](what_a_savepoint_holds.md) has what counts as a volume, what is skipped, and where a savepoint says what it left out.

## Who decides what is captured

By default a savepoint captures every part above, with the services stopped. You narrow that in two places: `arcave.*` labels in your compose file, per service, per mount and per named volume, and the `capture` section of `.arcave/config.yaml`, per kind. The most specific one wins.

```mermaid
flowchart LR
    volume["A named volume's own label<br/>arcave.capture, arcave.backend"]
    targets["The service's target lists<br/>arcave.mounts.exclude, include, fullcopy, cdc"]
    service["The service's defaults<br/>arcave.capture, arcave.volume.backend"]
    config["The config<br/>capture.*, snapshot.backend, writable_layers.backend"]
    plan(["The capture plan<br/>which units, by which backend,<br/>each service held how"])
    volume -- "else" --> targets -- "else" --> service -- "else" --> config
    config --> plan
```

| You can choose | Where |
|---|---|
| Whether a service, a mount, a named volume, a writable layer or an image is captured | [Capture labels](capture_labels.md), [`capture.*`](configuration.md#capture) |
| Which backend captures a volume, and how a writable layer is stored | [Volume backends](backends.md), [Images and container layers](images_and_layers.md) |
| How a service is held still: `stop`, `pause` or `live` | [Capture modes](capture_modes.md) |
| A command to run in the service before and after the capture | [Capture hooks](hooks.md) |

What is not yours to choose: the compose spec is always recorded; images are always stored deduplicated; a rollback's safety snapshot always stops every service and runs no hook; and a rollback restores what the savepoint holds, whatever the labels say now.

The plan is resolved **before anything stops**: a label arcave cannot read fails `savepoint create` with the project still running.

## The savepoint flow

```mermaid
flowchart TB
    subgraph up["The project is still running"]
        direction TB
        inspect["inspect<br/>read the project off the daemon"]
        plan["plan<br/>resolve the labels, render the compose spec"]
        pre["pre-capture hooks<br/>a checkpoint, a flush, a lock"]
        inspect --> plan --> pre
    end
    hold{"hold each service<br/>by its capture mode"}
    stop["stop<br/>consistent"]
    pause["pause<br/>crash-consistent"]
    live["live<br/>left running"]
    subgraph capture["capture"]
        direction TB
        volumes["every volume<br/>fullcopy or cdc"]
        images["each image<br/>once"]
        layers["each replica's writable layer<br/>committed"]
        yaml["project.yaml"]
    end
    release["release<br/>start or resume, wait for health checks"]
    post["post-capture hooks"]
    pre --> hold
    hold --> stop & pause & live
    stop & pause & live --> capture
    capture --> release --> post
```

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

```mermaid
flowchart TB
    prepare["prepare<br/>load the savepoint's spec and layers;<br/>the project is still running"]
    safety["safety snapshot<br/>stop, capture what the rollback overwrites"]
    teardown["teardown<br/>remove containers and networks, keep volumes"]
    build["build<br/>create the project from the savepoint's spec,<br/>each replica on its restored layer"]
    restore["restore<br/>every volume"]
    start["start<br/>wait for health checks"]
    reap["reap<br/>anonymous volumes the teardown orphaned"]
    revert(["revert<br/>back to the safety snapshot"])
    prepare --> safety --> teardown --> build --> restore --> start --> reap
    teardown & build & restore & start -. "on failure" .-> revert
```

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
