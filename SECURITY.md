# Security Policy

## Supported Versions

| Version               | Support Status |
|-----------------------|----------------|
| Latest stable release | Supported      |
| Older releases        | Unsupported    |

We recommend always running the latest release of arcave.

## Reporting a Vulnerability

**Please do not report security vulnerabilities through public GitHub issues.**

Report a vulnerability in arcave by emailing **security@greenmask.io**, or through
[GitHub's private vulnerability reporting](https://github.com/GreenmaskIO/arcave/security/advisories/new).

### What to include in your report

- A description of the vulnerability and its impact
- The affected version(s)
- Steps to reproduce, or a proof of concept
- Relevant configuration (redact credentials)
- Your suggested severity (Critical / High / Medium / Low)

### What to expect

- **Acknowledgement** within **72 hours**.
- **Initial assessment** within **7 days**.
- **Fix and disclosure**: we fix critical issues as quickly as we can and agree the
  disclosure timeline with the reporter.

We follow [coordinated vulnerability disclosure](https://en.wikipedia.org/wiki/Coordinated_vulnerability_disclosure)
and ask that you don't disclose the issue publicly until a fix is available.

## Security Model

arcave runs on a developer's machine against a local Docker daemon. A savepoint is a full
copy of a docker compose project's state:

- the bytes of every stateful volume;
- each container's writable layer and the image it was built on;
- the compose spec the project ran with, including its environment variables.

By default savepoints are stored **unencrypted** in the configured storage path. Anyone who
can read that path can read the project's data and any secrets it holds.

With [`encryption`](https://www.greenmask.io/docs/arcave/reference/configuration/#encryption)
switched on, arcave encrypts every object, apart from one marker holding the public key, to
your [age](https://age-encryption.org) key before it leaves the host. That protects the contents from whoever reads the store. Names and sizes
stay visible, and the data stays unencrypted in Docker on the host, as do the labels a
rollback puts on its containers, which carry the session's and the savepoint's names; see
[Storage and encryption](https://www.greenmask.io/docs/arcave/concepts/storage/#encryption-hides-contents-not-shape)
and [A deployment lives in the daemon](https://www.greenmask.io/docs/arcave/providers/compose/rollback_and_deployment/#a-deployment-lives-in-the-daemon).

## Security Considerations

### Docker daemon access

arcave needs the Docker API to stop, copy and recreate containers. Access to the Docker
socket is equivalent to root on the host. Run arcave only on machines and daemons you
trust.

### Stored data

- Point arcave only at development data. Don't take savepoints of production data unless
  it has been anonymized first, for example with [Greenmask](https://www.greenmask.io/).
- Restrict the storage path to your user (`chmod 700`).
- Keep secrets out of the compose file's `environment:`, or treat every savepoint as a
  secret.
- Keep the encryption key in `ARCAVE_ENCRYPTION_KEY`, not in `.arcave/config.yaml`. arcave
  keeps no copy of it, and a store whose key is lost cannot be read.
- `arcave savepoint remove` deletes a savepoint's record and its own data, but image data
  shared between savepoints and `cdc` snapshots stay until `arcave gc` collects them.
  `arcave session remove` deletes everything a session holds.

### Rollback

A rollback overwrites the project's volumes and recreates its containers. On a running
project, arcave takes a safety snapshot first, unless `rollback.safety_snapshot` is off, and
reverts to it if the rollback fails. The snapshot stays in the store with what it captured
until `arcave gc` retires it or `arcave savepoint remove` drops it.

### Capture hooks

A savepoint runs the commands its `arcave.hook.pre-capture` and `arcave.hook.post-capture`
labels name inside the service's containers, through the Docker API, as the container's
user or the one `.user` names. Whoever can write the compose file's labels can run commands
in those containers whenever a savepoint is taken, by you or by an agent through
`arcave mcp`. A hook that times out is not killed and runs on in the container.

### Local network services

By default (`backends.cdc.transport: stdio`) the `cdc` backend opens no port: it serves
each restic repository over a `docker exec` stream into the restic container, through the
Docker API connection arcave already holds. Under `transport: tcp` it runs a restic REST
server for the duration of a command, bound to `127.0.0.1` on a random port. Don't change
`backends.cdc.server_address` to a public interface.

### MCP server

`arcave mcp` lets an AI agent create savepoints, roll back, take an environment down
with its volumes, and delete sessions. It
communicates over stdio only and opens no network port. Give it to an agent only on a
project whose data you can afford to lose.

## Scope

In scope:

- Vulnerabilities in the arcave binary and its Go packages
- Writes or deletes outside the configured storage path
- Credential or secret leakage in logs, error messages or command output
- Insecure defaults that expose data
- Dependency vulnerabilities with a clear exploitation path in arcave

Out of scope:

- Vulnerabilities in Docker, docker compose or restic themselves
- Attacks by a user who already controls the Docker daemon
- Issues requiring physical access to the machine
- Social engineering

## Dependency Scanning

Audit the dependency tree locally with:

```bash
govulncheck ./...
```

Security fixes are documented in release notes and, where appropriate, in security
advisories.
