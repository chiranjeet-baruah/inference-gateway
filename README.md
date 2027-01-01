# inference-gateway

A Go HTTP server for an inference gateway. It currently exposes health and
readiness probes. Inference requests and provider routing are still to come.

## Run locally

Use Go 1.27.5 and Make. With GVM, run the following from the repository root.
If you installed Go directly, skip the first command.

```sh
gvm use go1.27.5
go version
GATEWAY_PROVIDER_ORIGIN=http://provider.invalid make run
```

In another terminal, check both probes.

```sh
curl -fsS http://127.0.0.1:8080/healthz
curl -fsS http://127.0.0.1:8080/readyz
```

Both return HTTP 200 and `ok` after startup. Readiness checks that the gateway
has started with valid configuration and is not shutting down. The gateway does
not connect to the provider yet, so the example can use a synthetic origin.
Ctrl+C or SIGTERM starts graceful shutdown. During shutdown, `/readyz` returns
HTTP 503 if the request reaches the handler. Once the listener closes, new
connections are refused. Treat both outcomes as not ready.

## Configuration

The server reads environment variables at startup. See [.env.example](.env.example)
for sample values. It does not load `.env` automatically.

| Variable | Local default | Purpose |
| --- | --- | --- |
| `GATEWAY_ADDR` | `127.0.0.1:8080` | TCP listen address. The image sets `:8080` so Docker can forward traffic. |
| `SHUTDOWN_TIMEOUT` | `8s` | Maximum time to drain active requests. Use a positive Go duration. |
| `GATEWAY_PROVIDER_ORIGIN` | None (required) | HTTP or HTTPS origin, without credentials, a non-root path, query, or fragment. |
| `GATEWAY_PROVIDER_KEY_ENV` | Unset | Optional name of an environment variable that holds a provider key. If set, the referenced variable must be nonempty. |

To run on another port, set `GATEWAY_ADDR=127.0.0.1:9090` in the startup command.

## Development

- [cmd/gateway](cmd/gateway) starts the server and handles shutdown.
- [internal/config](internal/config) reads and validates environment settings.
- [internal/handler](internal/handler) defines HTTP routes and handlers.

Use golangci-lint v2.16.0 to match CI. The race detector requires a C compiler.

| Command | Purpose |
| --- | --- |
| `make build` | Build `bin/gateway` |
| `make test` / `make test-race` | Run tests with or without race detection |
| `make coverage` | Write `coverage.out` and show coverage by function |
| `make fmt` | Format Go source files |
| `make check` | Check formatting, module metadata, vet, race tests, build and lint |
| `make clean` | Remove the local binary and coverage report |

## Docker and CI

```sh
make docker-build
docker run --rm --stop-timeout 10 -p 127.0.0.1:8080:8080 \
  -e GATEWAY_PROVIDER_ORIGIN=http://provider.invalid inference-gateway:dev
```

[CI](.github/workflows/ci.yml) runs on pull requests and pushes to any branch.
Run `make check`, `make scan-secrets` and `make docker-test` to reproduce the checks locally.
The Docker test builds the image, starts a container on a temporary loopback
port, checks both probes with curl, and verifies a clean shutdown while idle.

The example sets a 10-second container stop timeout for the default 8-second
gateway drain. This leaves time to close connections and exit. If you increase
`SHUTDOWN_TIMEOUT`, set a longer container stop timeout. For example, use
`docker run --stop-timeout 15` with `SHUTDOWN_TIMEOUT=10s`.

### Secret scanning

The **Secret scan** job runs [Gitleaks](https://github.com/gitleaks/gitleaks)
in Docker and fails on suspected credentials. Findings are redacted in the logs.
Run `make scan-secrets` after committing and before pushing. It scans the history
reachable from `HEAD`, including earlier commits where a secret was later removed.
Staged and uncommitted changes are outside the scan.

If a real credential was pushed, revoke or rotate it immediately. Removing it
from the latest file alone leaves it in Git history.

## Coding agents

[AGENTS.md](AGENTS.md) contains the shared development instructions.
[CLAUDE.md](CLAUDE.md) imports them for Claude Code.
