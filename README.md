# Olhy Gateway

**English** · [Português](README.pt-BR.md)

**Website:** [gateway.olhy.com.br](https://gateway.olhy.com.br) — request simulator, plugins and quick start.

An open source (MIT) API gateway written in Go, for any team that wants a single
binary in front of its traffic. It routes by method, host, path, header and
priority, balances across targets with health checks, enforces authentication and
limits per route, and ships with a built-in admin console and error telemetry.

No platform is required: one binary, one configuration file and, optionally,
Redis. It works for a side project as well as for a platform with several teams
and services.

> **Status:** pre-1.0, under active development. Configuration and the admin API
> may change between releases; there is no compatibility guarantee with older
> formats. Contributions are welcome — see [`CONTRIBUTING.md`](CONTRIBUTING.md).
>
> **Production/regulated environments:** read [`PRODUCTION-READINESS.md`](PRODUCTION-READINESS.md)
> and [`THREAT-MODEL.md`](THREAT-MODEL.md) before exposing the gateway. They list
> what is enforced in code and which controls (edge WAF/DDoS, KMS/HSM, SIEM/WORM,
> multi-replica coordination, pentest/compliance) must exist outside the binary.

The landing page lives in [`site/`](site/README.md) and is published to GitHub
Pages by [`.github/workflows/pages.yml`](.github/workflows/pages.yml) at
`https://olhy-services.github.io/olhy-gateway/`.

## Features

**Traffic**
- Routing by method, host (wildcards), path (`/prefix`, `=/exact`, `~regex`),
  headers and priority.
- Per-route `strip_path` and `preserve_host`.
- Balancing: `round_robin`, `weighted_round_robin`, `least_connections`,
  `random`, `consistent_hash` and `ip_hash`.
- Retries with target re-selection, connect/read timeouts and keep-alive pools
  per service.
- Response streaming and WebSockets.
- Active (periodic HTTP) and passive (failure-based ejection) health checks.
- Global in-flight request limit (`max_in_flight`) and per-route concurrency
  limit.

**Security**
- Routes marked `private` require an authentication plugin; the configuration is
  rejected otherwise.
- `key-auth`, `basic-auth`, `jwt` (HS/RS/ES, JWKS), `hmac-auth` (inbound
  verification and outbound signing, including a signed body), `mtls-auth` and
  `ip-acl`.
- Outbound requests signed with HMAC-SHA256 and a time window.
- TLS on listeners, optional mutual TLS (`client_ca`) and upstream TLS
  verification.
- Per-route cache with TTL, in memory or Redis.
- Configurable anonymisation of response JSON fields (`mask`, `remove`, `hash`).
- Response encryption with an RSA public key: the client decrypts with the
  private key (RSA-OAEP envelope + AES-256-GCM).
- Response signature with HMAC so the client can verify integrity.

**Control**
- REST admin API with a Bearer token compared in constant time.
- Built-in web console (no build step, no CDN) with token login stored in
  `sessionStorage`.
- Create, edit and delete routes, services and consumers from guided dialogs; the
  whole configuration is validated and hot-applied.
- Collapsible sidebar (preference saved locally) and a topology view of
  consumers → routes → services → upstreams → targets.
- No native browser dialogs: confirmations and forms use the console's own
  accessible dialog.
- Hot configuration reload: a new configuration only goes live if it compiles;
  the previous one keeps serving on failure.
- Atomic YAML/JSON persistence with `0600` permissions (disable with
  `-persist=false`).
- `olhyctl` CLI for status, configuration, routes, errors and token rotation.
- Prometheus metrics at `/metrics`.
- 4xx/5xx error telemetry with an in-memory ring buffer and a rotating JSONL
  file.
- Console branding (title, logo and accent colour) editable in the console.

## Install

### Prebuilt binaries

Download the archive for your OS/architecture from the
[releases page](https://github.com/olhy-services/olhy-gateway/releases), verify it
against `checksums.txt` and install:

```bash
tar -xzf olhy-gateway_*_linux_amd64.tar.gz
sudo install -m 0755 olhy-gateway olhyctl /usr/local/bin/
olhy-gateway -version
```

Every archive ships with a CycloneDX/SPDX SBOM and a SHA-256 checksum. Release
artifacts are covered by a GitHub build provenance attestation, verifiable with
`gh attestation verify <file> --repo olhy-services/olhy-gateway`.

### go install

```bash
go install github.com/olhy-services/olhy-gateway/cmd/gateway@latest
go install github.com/olhy-services/olhy-gateway/cmd/olhyctl@latest
```

### Container image

```bash
docker run --rm \
  -p 8080:8080 -p 8001:8001 \
  -e OLHY_ADMIN_TOKEN="change-this-token" \
  -v olhy-gateway-data:/data \
  ghcr.io/olhy-services/olhy-gateway:latest
```

Images are published for `linux/amd64` and `linux/arm64` with OCI labels, an
SBOM attestation and a multi-arch manifest.

## Quick start

Requirements: Go 1.26+ (or Docker).

```bash
cp config/gateway.example.yaml config/gateway.yaml
# point the upstream in config/gateway.yaml at your service (the example uses 127.0.0.1:9000)

export OLHY_ADMIN_TOKEN="change-this-token"
go run ./cmd/gateway -config config/gateway.yaml
```

- Proxy: `http://localhost:8080`
- Console: `http://localhost:8001`
- Metrics: `http://localhost:8001/metrics` (token required)

### Docker Compose

Starts the gateway plus a demo upstream (`traefik/whoami`):

```bash
OLHY_ADMIN_TOKEN="change-this-token" docker compose up --build
```

```bash
curl http://localhost:8080/public/
curl -H "X-API-Key: demo-key-change-me" http://localhost:8080/api/
```

The `gateway-data` volume holds `gateway.yaml` and telemetry. On first boot the
file is seeded from the image.

### Local build

```bash
make build          # bin/olhy-gateway and bin/olhyctl
make test           # go test ./...
make check          # gofmt + go vet + tests
```

## Configuration

Configuration is a single YAML (or JSON) document. The full reference lives in
[`config/gateway.example.yaml`](config/gateway.example.yaml). The `request-id`
plugin is injected globally by default and can be overridden via `plugins`.

```yaml
version: "1"

gateway:
  proxy_listen: ":8080"
  admin_listen: ":8001"
  max_body_bytes: 10485760
  max_request_bytes: 10485760
  max_in_flight: 4096
  trusted_proxies:
    - 10.0.0.0/8
  access_log: true

admin:
  # set via OLHY_ADMIN_TOKEN / OLHY_ADMIN_TOKEN_FILE in production
  audit_file: .data/admin-audit.jsonl
  require_approval: false

telemetry:
  enabled: true
  file: .data/telemetry.jsonl
  max_entries: 1000
  max_file_mb: 16
  capture_4xx: true
  retention_days: 30

upstreams:
  - name: orders
    algorithm: least_connections
    targets:
      - url: http://10.0.0.11:8080
      - url: http://10.0.0.12:8080
    health_checks:
      active:
        path: /health
        interval: 10s
        timeout: 2s

services:
  - name: orders-api
    upstream: orders
    retries: 2

routes:
  - name: orders
    service: orders-api
    paths: ["/orders"]
    methods: [GET, POST]
    strip_path: true
    visibility: private
    plugins:
      - name: key-auth
        config:
          key_names: [X-API-Key]
          hide_credentials: true
      - name: rate-limit
        config:
          limit: 120
          window: 1m
          key: consumer
```

### Environment variables

| Variable | Effect |
|---|---|
| `OLHY_CONFIG` | Configuration file path (default `config/gateway.yaml`) |
| `OLHY_ADMIN_TOKEN` | Admin token; overrides the file value |
| `OLHY_PROXY_LISTEN` | Proxy listen address |
| `OLHY_ADMIN_LISTEN` | Console listen address |
| `OLHY_REDIS_URL` | Redis URL (shared rate limit/cache) |
| `OLHY_PERSIST` | `false` disables persisting console changes |
| `OLHY_LOG_LEVEL` | `debug`, `info`, `warn`, `error` |
| `OLHY_LOG_FORMAT` | `json` (default) or `text` |

The control plane is fail-closed and requires `admin.token`,
`admin.tokens` (roles `viewer`/`operator`/`admin`) or `admin.oidc`
(JWT with issuer/audience/JWKS and optional MFA). `admin.allow_insecure` is
rejected. Use `admin.require_approval: true` for two-person configuration
changes; revisions are versioned with actor/hash and can be rolled back.
Administrative actions are recorded in a hash-chained audit journal
(`/api/v1/audit`). See `THREAT-MODEL.md` for residual risks.

### Public and private routes

`visibility: public` is the default. `visibility: private` requires at least one
authentication plugin (`key-auth`, `basic-auth`, `jwt`, `hmac-auth` or
`mtls-auth`) on the route, inherited from the service/global scope or declared
on the route itself. Private routes without authentication prevent the
configuration from being applied.

### Accepted methods

Use `methods` to restrict a route. Without `methods`, the router accepts any
method (plugins may still reject). For CORS, include `OPTIONS` on the route or
handle preflight in an earlier service.

## Plugins

Execution order follows priority (requests) and the reverse order for responses
where applicable.

| Plugin | Main fields |
|---|---|
| `request-id` | `header` |
| `ip-acl` | `allow`, `deny` (CIDRs) |
| `key-auth` | `key_names`, `query_param`, `hide_credentials` |
| `basic-auth` | `realm`, `hide_credentials` |
| `jwt` | `secret` or `public_key` or `jwks_url`, `algorithm`, `issuer`, `audience`, `require_exp`, `leeway` |
| `hmac-auth` | `mode` (`verify`, `sign`, `both`), `header`, `key_header`, `timestamp_header`, `clock_skew`, `sign_body`, `key_id`, `secret` |
| `mtls-auth` | `require_consumer`, `trust_forwarded_header` |
| `rate-limit` | `limit`, `window`, `key` (`ip`, `header`, `consumer`), `policy` (`local`, `redis`), `fail_open` |
| `concurrency-limit` | `limit`, `wait` |
| `circuit-breaker` | `failure_threshold`, `success_threshold`, `timeout`, `half_open_max`, `status_codes` |
| `cors` | `origins`, `methods`, `headers`, `expose_headers`, `credentials`, `max_age` |
| `cache` | `ttl`, `strategy` (`memory`, `redis`), `methods`, `status_codes`, `vary_headers`, `cache_control`, `cache_authorized` |
| `response-redact` | `fields` (`password`, `user.cpf`, `items[].token`), `mode` (`mask`, `remove`, `hash`), `replacement` |
| `response-encryption` | `public_key` (RSA PEM), `key_id`, `content_types`, `min_length` |
| `response-signature` | `secret`, `header`, `timestamp_header` |

Consumers hold credentials:

```yaml
consumers:
  - username: mobile-app
    custom_id: app-001
    key_auth: ["key-1"]
    basic_auth:
      - username: app
        password: secret
    jwt:
      - key: issuer-1
        secret: hs256-secret
    hmac:
      - key_id: billing-v1
        secret: hmac-secret
    plugins:
      - name: rate-limit
        config: { limit: 300, window: 1m, key: consumer }
```

### Outbound HMAC signing

With `hmac-auth` in `mode: sign`, the gateway signs the request to the upstream:

- `X-Gateway-Key-Id`: key identifier;
- `X-Gateway-Timestamp`: epoch in seconds;
- `X-Gateway-Signature`: `sha256=` + HMAC-SHA256 hex.

Canonical string: `METHOD\nPATH\nQUERY\nTIMESTAMP\nSHA256(body)`. PATH is the path
received by the gateway (before `strip_path`). With `sign_body: true` the body is
read and signed. All header names are configurable.

### Response encryption

`response-encryption` generates an AES-256 key per response, encrypts the body
with GCM and encrypts the AES key with RSA-OAEP using the configured public key.
The client receives a JSON envelope:

```json
{
  "alg": "RSA-OAEP-256+A256GCM",
  "key_id": "client-1",
  "encrypted_key": "base64",
  "iv": "base64",
  "data": "base64"
}
```

The client decrypts `encrypted_key` with the RSA private key and `data` with
AES-256-GCM using `iv`. Keep the private key on the client, never on the gateway.

## Admin console

Open `http://localhost:8001`, enter the token and use the sections: overview,
routes, services, upstreams, consumers, plugins, errors, topology, configuration
and appearance.

- The token lives only in the tab's `sessionStorage`; the server never stores it.
- **Routes**, **Services** and **Consumers** have create/edit/delete actions. Each
  form validates its fields before saving and applies the whole configuration
  through `PUT /api/v1/config`; the gateway rejects the change and keeps serving
  the previous configuration if it does not compile.
- Consumer secrets are write-only in the form: usernames and key IDs are shown,
  but password/JWT/HMAC secrets are left blank and kept when the field is saved
  unchanged.
- **Topology** draws the live request path. Drag nodes to rearrange, use the wheel
  or the +/− buttons to zoom, `Fit` to frame everything, and open the text list for
  the accessible version. On narrow screens the text list is open by default.
- The sidebar collapses to icons; the choice is stored in `localStorage`.
- Configuration is edited as YAML, validated and hot-applied. The admin token and
  Redis password are preserved when their fields are submitted empty.
- **Errors** shows telemetry captures with status, route, target, request id and
  sensitive headers masked.
- **Appearance** changes the console title, logo and accent colour (applied as a
  CSS variable).
- Rotating the token invalidates the previous one immediately; the new value is
  shown only once.
- No `window.alert`, `confirm` or `prompt`: confirmations and forms use the
  console's own `<dialog>` with trapped focus and ESC support.

### Admin API

Every route below requires `Authorization: Bearer <token>` (except `/health`,
`/ready` and `/api/v1/public/ui`).

| Method | Path | Description |
|---|---|---|
| GET | `/health` | unauthenticated liveness |
| GET | `/ready` | readiness with current build |
| GET | `/metrics` | Prometheus metrics |
| GET | `/api/v1/overview` | summary with counters |
| GET | `/api/v1/status` | control state |
| GET | `/api/v1/config` | current configuration (secrets masked) |
| PUT/POST | `/api/v1/config` | validate, apply and persist |
| POST | `/api/v1/config/validate` | validate without applying |
| POST | `/api/v1/config/reload` | reload the file from disk |
| GET | `/api/v1/config/export` | export YAML (`?secrets=1` includes secrets) |
| GET | `/api/v1/routes` | routes and effective plugins |
| GET | `/api/v1/services` | services and targets |
| GET | `/api/v1/upstreams` | upstreams, targets and health checks |
| GET | `/api/v1/consumers` | consumers (without credentials) |
| GET | `/api/v1/plugins` | available and in-use plugins |
| GET | `/api/v1/telemetry/errors` | list with `q`, `status`, `route`, `level`, `since`, `limit` |
| GET | `/api/v1/telemetry/errors/{id}` | single error detail |
| DELETE | `/api/v1/telemetry/errors` | clear telemetry |
| GET | `/api/v1/telemetry/summary` | aggregates |
| POST | `/api/v1/ui` | title, logo and colour |
| POST | `/api/v1/admin/token/rotate` | generate a new token |

### CLI

```bash
export OLHY_ADMIN_URL="http://127.0.0.1:8001"
export OLHY_ADMIN_TOKEN="..."

olhyctl status
olhyctl routes
olhyctl upstreams
olhyctl errors -status 502 -limit 20
olhyctl config get > backup.yaml
olhyctl config validate -f gateway.yaml
olhyctl config apply -f gateway.yaml
olhyctl config reload
olhyctl ui -title "My Gateway" -logo GW -accent "#1d4ed8"
olhyctl token rotate
```

## Operations

- `SIGINT`/`SIGTERM`: graceful shutdown honouring `gateway.shutdown_timeout`.
- `SIGHUP`: reload the configuration file from disk.
- Changes to `proxy_listen`, `admin_listen` or TLS only apply after a restart; the
  console warns about this.
- A hot-applied configuration never drops in-flight requests: each snapshot is
  reference counted and only releases connections/health checks when the last
  request finishes.
- Without Redis, rate limit and cache are local to the process. With multiple
  replicas, use `redis.url` and `policy: redis`.

Next steps (a published load test, configuration shared across replicas,
tracing) are listed in [docs/ROADMAP.md](docs/ROADMAP.md) (Portuguese).

## Telemetry

4xx (optional) and 5xx errors are stored in memory (up to `max_entries`) and in
JSONL with size-based rotation (`max_file_mb`). The file is `0600`. Headers such
as `Authorization`, `Cookie` and `X-API-Key` are replaced with `[redacted]`. Query
strings containing `token`, `apikey`, `secret`, `password` and `signature` are
masked in the recorded path.

## Comparison with Kong

| Aspect | Olhy Gateway | Kong |
|---|---|---|
| Language | Go, single binary | Lua/OpenResty |
| Configuration | YAML/JSON file + admin API | database or declarative (decK) |
| Plugins | built in, no external runtime | large ecosystem, Lua/Go plugins |
| Console | built-in console | Kong Manager (Enterprise) or external |
| Dependencies | none required; Redis optional | PostgreSQL/Redis/as needed |
| Extensibility | Go interface compiled into the binary | plugins loaded at runtime |

The goal is not Kong format compatibility, but delivering the critical gateway
path with fewer moving parts and simple operation.

## Layout

```
cmd/gateway          main binary
cmd/olhyctl          admin CLI
internal/config      model, defaults and validation
internal/router      route matching
internal/balancer    algorithms and passive health
internal/health      active health checks
internal/plugin      contract, chain, consumers and helpers
internal/plugins     plugin implementations
internal/runtime     config compilation and snapshot swap
internal/proxy       HTTP data plane
internal/telemetry   error capture and persistence
internal/admin       API and built-in console
internal/control     apply/validate/persist
internal/server      listeners, TLS and shutdown
internal/{cache,redis,ratelimit,jwt,metrics,store,logging,version}
config/              example configuration
```

## Development

```bash
gofmt -w .
go vet ./...
go test ./...
go test -race ./...
```

Integration tests cover the proxy, key auth, rate limit, cache, redaction, HMAC,
telemetry, admin API, token rotation and configuration swap.

### Releasing

Releases are cut from a semantic version tag and built by GoReleaser in CI:

```bash
make release-check          # validates .goreleaser.yaml
make snapshot               # local build into dist/ (no publish)
git tag -a v0.1.1 -m "v0.1.1"
git push origin v0.1.1
```

The release workflow builds Linux, macOS and Windows binaries for `amd64` and
`arm64`, publishes checksums and SBOMs, and pushes the multi-arch image to
`ghcr.io/olhy-services/olhy-gateway`.

## Contributing

The project is open to anyone: issues with bugs or proposals, pull requests with
fixes, new plugins or documentation improvements. Before opening a PR:

```bash
make check     # gofmt + go vet + go test
make test-race # when touching concurrency
```

Keep the existing code style, add tests for new behaviour and never include real
secrets in configuration, tests or examples. Contract changes (configuration,
admin API, plugin headers) must update the README and
`config/gateway.example.yaml` in the same change.

For vulnerabilities, follow [`SECURITY.md`](SECURITY.md) — do not open a public
issue. This project follows the [`CODE_OF_CONDUCT.md`](CODE_OF_CONDUCT.md).

## Security

Read [`SECURITY.md`](SECURITY.md). In short: run the console on a private network
or behind mTLS, use a strong token, keep the configuration file at `0600`, set
`trusted_proxies` only to trusted networks and never commit
`config/gateway.yaml`.

## License

MIT. See [`LICENSE`](LICENSE).
