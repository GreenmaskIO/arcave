---
title: Rollback and deployment
description: How a rollback rebuilds a Docker Compose project from the spec its savepoint recorded, a project with no containers, the deployment labels on the daemon, and the compose settings a rollback does not put back.
keywords: [arcave compose provider, rollback, compose spec, deployment labels, inflight marker, anonymous volumes, podman, docker compose]
---

# Rollback and deployment

A rollback restores **the project the savepoint recorded**, not the one that is running. A service added since is gone. One removed comes back. A changed image, port, environment variable or healthcheck goes back to what it was. That is why `project.yaml` is committed beside the record: it is what the project is rebuilt from. Replicas come back under the numbers they had, gaps included. A few compose settings do not survive this — see [Some compose settings do not survive a rollback](#some-compose-settings-do-not-survive-a-rollback).

Compose gives a service one image, but a savepoint holds a layer per replica, so the first replica is created by compose and every further one is rebuilt on its own layer, under the name and number the savepoint recorded.

Volumes are **kept** when the containers are removed: a volume arcave did not capture has no copy anywhere, so deleting it would be unrecoverable. Only the anonymous volumes a restore replaced are removed afterwards.

After a rollback, a container whose layer was restored runs on an `arcave/…:sp-<savepoint id>` image tag rather than on the image its compose file names. A `docker compose up` from your compose file recreates it on the compose file's image and drops the restored layer; roll back again to get it back.

## A project with no containers

A rollback also works on a compose project that has no containers — one never started here, or taken down with `docker compose down`. There is nothing to stop and nothing live to keep, so it takes a short path: no stop, no safety snapshot, no teardown. It loads the layers, creates the project from the spec, restores the volumes and starts the services. [`arcave up`](../../reference/cli/up.md) takes the same path on purpose, and refuses when anything of the compose project is left; [`arcave down`](../../reference/cli/down.md) ends an environment so that nothing is.

A named volume the project still owns — one `docker compose down` left behind — is overwritten with a warning. Set [`compose.leftover_volumes`](configuration.md#compose) to `refuse` to fail instead, before anything is loaded:

```text
compose project is not running but its volumes survive: myapp_pgdata
```

If this rollback fails, arcave removes what it created, including the volumes the project did not have before. With no safety snapshot to return to, the recovery from an interrupted one is to run the same rollback again.

## The safety snapshot's replay

If any step past the safety snapshot fails — a restore error, or services that never become healthy — arcave replays the safety snapshot through the very same backend instances that took it: it loads its layers back, creates the project again as it was, restores its volumes, starts the services, and reports the original error.

With the `cdc` backend the safety capture is an increment in the same per-volume repository, on the same host and the same path, which is exactly what restic picks a parent by. The undo therefore costs almost nothing. Retiring the safety snapshot leaves its restic snapshots in the repository, as `savepoint remove` does; the next [`arcave gc`](../../reference/cli/gc.md) forgets them and prunes what only they held.

## The interrupted-rollback marker on the daemon

The marker lives on the daemon the rollback runs against, not in the checkout: an empty `local` volume named `arcave-inflight-<compose project>-<uuid>`, mounted nowhere and carrying no compose labels. The marker is in its labels — `io.arcave.inflight.arcave-project`, which it is looked up by, then `compose-project`, `session`, `target`, `safety` (empty when there is none), `phase`, `at` and a `description`. A volume's labels never change, so each write creates a new volume and removes the ones before it; a reader takes the newest by `at`. A finished rollback removes them all.

There is one marker per daemon and arcave project: every checkout or machine with the same `project.name` sees it against that daemon, and removing `.arcave/` leaves it. Another daemon — another `DOCKER_HOST` or docker context, another Podman user, rootless or rootful — has its own marker, as it has its own containers.

**After an interrupted rollback.** In phase `recreating`, under `--no-safety-snapshot` the teardown itself may have failed, with the project still running: if `docker compose ps` shows it whole, removing the marker volume keeps it. In phase `restore-done`, starting the compose project and removing the marker volume keeps the rollback, if that is what you want. After a recovery, the anonymous volumes the interrupted attempt orphaned are not removed: find them with `docker volume ls --filter dangling=true`.

**Removing the marker by hand** makes arcave forget the rollback was interrupted; do it only once the environment is what you want. Find its volume by the compose project, then remove it:

```shell
docker volume ls --filter label=io.arcave.inflight.compose-project=myapp
docker volume rm arcave-inflight-myapp-019e8492-…
```

**A marker volume whose labels do not read** — edited by hand, or written by another arcave — is an error naming it, and every command that reads the marker fails on it, `down --force` and `status` included. Removing that volume, as above, is the way out.

## A deployment lives in the daemon

A rollback labels the containers it builds, and `status` reads what is deployed off those labels. They live in the daemon the rollback ran against: another daemon (`DOCKER_HOST`) holds none. They are plain text there, the session's and the savepoint's names included, under `encryption.enabled` too: anyone who can `docker inspect` the containers reads them.

A network or named volume that a rollback, an `arcave up` or a revert creates says which build created it, in `io.arcave.origin.*` labels: the arcave project (`arcave-project`), the session by id and name (`session-id`, `session-name`), the savepoint by id and name (`savepoint-id`, `savepoint-name`), and when it was built (`created-at`). That is where the object came from, not what runs now: a named volume outlives the rollbacks after it, and so does a network [another compose project shares](#a-network-another-compose-project-shares), which keeps the labels it was created with. An external network or volume, one your own `docker compose up` created and an anonymous volume carry none. What is deployed now is the containers' labels.

```bash
docker network ls --filter label=io.arcave.origin.arcave-project=<arcave-project>
docker volume ls --filter label=io.arcave.origin.savepoint-name=<savepoint>
```

The [inflight marker](../../internals/guarantees.md#the-interrupted-rollback-marker) an interrupted rollback leaves lives there too, as a volume: every checkout and machine with the same `project.name` sees it against that daemon, and another daemon — another `DOCKER_HOST` or docker context, another Podman user, rootless or rootful — has its own.

### A volume prune can delete the inflight marker

`docker volume prune -a`, `podman volume prune -a` and `podman system prune --volumes` delete the marker's volume, since nothing mounts it; a plain `docker volume prune` keeps it. arcave then forgets that a rollback was interrupted, and the next command builds on a half-written environment without a refusal. Don't prune volumes while a rollback is interrupted.

The same prunes delete a held compose project lock's volume (`arcave-lock-…`). The holder notices at its next renewal, within 5 seconds, and stops before its next destructive step with `compose project lock on the daemon lost`; a second arcave command may have started in between. Don't prune volumes while arcave runs on the daemon.

### Bind mounts are shared by every daemon of the machine

A bind mount's host directory is the same for every daemon and Podman user on the machine, while the marker is each daemon's own. A rollback interrupted while writing into a bind under one daemon or user leaves the directory half-written, and nothing marks it under another.

## An `arcave up` over a present environment

Every container and every volume of the compose project counts, not only those the savepoint restores: compose would reuse a volume it found and mix its old data into the build. A `docker compose down` without `-v` leaves the named volumes, and they refuse an `up` all the same:

Error: `the daemon holds the compose project already`

A network holds no data, and does not refuse it.

## A network another compose project shares

A rollback recreates no network that containers of another compose project are on: it keeps the network as it is, even
where the savepoint recorded it otherwise, and the other project's containers stay attached. The rollback logs the
network and the containers by name.

Every other network is built as your compose file declared it, so the `docker compose up` you run afterwards keeps it.

## What an `arcave down` takes

arcave takes everything of the compose project off the daemon: its containers, its networks, the volumes it owns, its containers' anonymous volumes and its [restored layer tags](../../reference/cli/rollback.md#output). Bind mounts — your own host directories — and external volumes stay. Where `docker compose down` leaves the named volumes behind, `arcave down` leaves nothing for an [`arcave up`](../../reference/cli/up.md) to trip on.

A rollback and an `up` label every container they build with `io.arcave.deployment.*` — the arcave project, the session and the savepoint. `down` reads those labels on every replica before it removes anything, and goes ahead only when each one names this session of this arcave project. A one-off container or a hook's runner names no deployment and is not judged; it goes with the rest. A compose project the daemon holds nothing of is not refused: `down` reports that there was nothing to take down.

## Limits

### Some compose settings do not survive a rollback

arcave rebuilds the project from what Docker reports, and Docker doesn't keep everything a compose file says. Your compose file itself is never changed. After a rollback:

* `build`, `profiles`, `develop` and `x-` keys are not applied; the image that was already built keeps running. Services you rebuild often belong in a compose project of their own, which a rollback does not touch — see [Rolling back data, not code](../../use_cases/stateless_services.md).
* `pre_start`, `post_start` and `pre_stop` hooks do not run.
* `env_file` is not applied; the variables it set are kept.
* An optional `depends_on` (`required: false`) becomes required.
* A container gets a new MAC address.
* A network's subnet may change where Docker picked it; a subnet your compose file declares stays.
* A named volume whose driver, options or labels changed since the savepoint is recreated with the savepoint's settings when the savepoint holds its data. One the savepoint does not hold keeps its current settings and data, with a warning naming it.
* On Podman, what it does not store is not put back: `sysctls`, a fixed `ipv4_address`, `domainname`, a network's IPAM options and `attachable`, a network's `driver_opts` under the names you gave them, a volume's `nocopy`, the `max-file` of a log, and a `cap_drop` of a capability Podman never grants are dropped. A long-syntax bind declaring no propagation comes back with `propagation: private`, Podman's default for it, and a long-syntax `tmpfs` comes back in the `tmpfs:` shorthand. A tag beside a digest (`postgres:16@sha256:…`) comes back as the digest alone, and a port published without a host port comes back fixed to the one Podman picked. What Podman set itself and reports as if declared — `oom_score_adj` and the `nofile`/`nproc` limits — is recorded as is.
* Podman refuses `links:` when it creates a container (`link is not supported`), so a project declaring them does not run on it.
* Nothing is guaranteed to work between Docker and Podman: Docker Engine, Docker Desktop, Colima and OrbStack are one side, Podman the other. arcave converts nothing and checks nothing. The spec it assembles on one carries defaults the other refuses or spells differently, so a rollback across can fail after the project has stopped, with compose's own error.

### `docker compose up` recreates every container a rollback built

Running `docker compose up` by hand after a rollback recreates every container the rollback built from your compose file, a service with no restored container files too: arcave builds the containers from what Docker reports, image and engine defaults included, and compose takes those for a change to the service. The container files the rollback restored are dropped. Volume data stays, and so do the networks — on Podman, a network declaring what Podman does not store, listed above, is recreated. [`arcave status`](../../reference/cli/status.md) says which containers were recreated; once every one was, nothing on the daemon remembers the rollback, and it reports the compose project as not deployed by arcave.

### `docker compose run` recreates the services it depends on

After a rollback, `docker compose run` of a service with `depends_on` recreates the services it depends on from your compose file, as `docker compose up` does, and drops the container files the rollback restored in them. Run it with `--no-deps`, or `docker compose exec` into the running container. A service without `depends_on` runs beside the rolled-back ones and touches nothing.

### A network the project created and later declared `external` is still its own

arcave reads the running project, and a network the compose project once created keeps the project's labels after you mark it `external: true` in your compose file. A rollback and an `arcave down` treat it as the project's: they remove it, and the rollback builds it again. Only a network containers of [another compose project](#a-network-another-compose-project-shares) are on is kept. Create the network outside the project, with `docker network create`, and it carries no such labels.

### A failed rollback can leave anonymous volumes behind

When a rollback fails after building the project and arcave puts the previous state back, the anonymous volumes of the containers it built and then removed stay in Docker. They hold nothing the project needs; remove them by name with `docker volume rm`.

### A bind the daemon can only read fails the rollback after the stop

A rollback writes into a bind mount's host directory only once the project is stopped, and nothing checks beforehand that the daemon may write there. When the daemon sees the directory read-only — a VM that mounts your home directory without write access, such as a Lima instance — the restore fails with `Read-only file system`, the revert fails on the same bind, and the compose project is left `inconsistent`; a recovery to the safety snapshot fails the same way. Make the directory writable to the daemon, or move the bind inside the VM, then take the environment down with [`arcave down --force`](../../reference/cli/down.md) and bring it up with [`arcave up`](../../reference/cli/up.md).

### A volume added since the savepoint stays

A rollback removes the containers and networks the savepoint does not declare, and never a volume. A named volume of the compose project that was added after the savepoint was taken stays in Docker with its data, mounted by nothing. The rollback's result names each one in a `volume-undeclared` notice, on a terminal, in the JSON and in the MCP tool's answer alike. The next savepoint captures it, so it travels on from savepoint to savepoint until you remove it with `docker volume rm`. An [`arcave down`](../../reference/cli/down.md) removes it with the rest.

### A rollback without a safety snapshot goes by the savepoint's spec

`--no-safety-snapshot` reads nothing of the live project, so `compose down` knows only what the savepoint recorded. Containers go whatever the spec says, but a network the live project declares and the savepoint doesn't stays in Docker, and the next savepoint records it. A service is stopped within the savepoint's `stop_grace_period`, not the live one. Remove such a network with `docker network rm`.
