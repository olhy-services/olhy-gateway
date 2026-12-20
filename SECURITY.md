# Security Policy

**English** · [Português](SECURITY.pt-BR.md)

## Scope

This document covers `olhy-gateway`, the binary that sits between the internet
and your services. The gateway is the main exposure point: everything it accepts,
forwards or records must be treated as a trust boundary.

## Reporting a vulnerability

Please do not open a public issue. Use one of the private channels:

1. The repository's **Security** tab on GitHub → **Report a vulnerability**.
2. Email `security@olhy.com.br` with the subject
   `olhy-gateway: vulnerability`.

Include version/commit, relevant configuration (without secrets), reproduction
steps and expected impact. We will confirm receipt and agree on a fix timeline
according to severity. We ask that disclosure be coordinated.

## Threat model

Protected assets:

- **Consumer credentials**: API keys, basic auth passwords, HMAC secrets, JWT
  keys.
- **Admin token**: grants full control over configuration and the console.
- **Configuration**: defines routes, upstreams and plugins; a mistake here
  exposes internal services.
- **Traffic**: authentication headers, cookies, bodies with personal data.
- **Telemetry**: errors with paths, headers and request identifiers.

Trust boundaries:

- Internet → proxy listener (`proxy_listen`).
- Admin network → console listener (`admin_listen`).
- Gateway → upstreams.
- Gateway → Redis (when enabled).

Adversaries considered: an anonymous internet client, an authenticated client
with a low-privilege credential, an attacker on the internal network, and
operational error (wrong configuration applied).

## Implemented controls

### Control plane

- Every `/api/v1/*` route and `/metrics` requires a credential
  (`Authorization: Bearer` or `X-Admin-Token`; `/health`, `/ready` and
  `/api/v1/public/ui` are public).
- Credentials are fail-closed: legacy `admin.token`, named `admin.tokens` with
  roles `viewer`/`operator`/`admin`, or OIDC JWT (`admin.oidc`) with
  issuer/audience/JWKS validation and optional MFA (`acr`/`amr`).
  `admin.allow_insecure` is rejected.
- Tokens are compared in constant time (`crypto/subtle`); failed attempts are
  rate limited per IP and counted in Prometheus.
- `admin.require_approval` implements two-person approval for configuration
  changes; accepted revisions are versioned with actor/hash and support
  rollback. Administrative actions are recorded in a SHA-256 hash-chained
  journal (`admin-audit.jsonl`, `0600`) exposed at `/api/v1/audit`.
- Secret-to-file mounts (`OLHY_ADMIN_TOKEN_FILE`, `OLHY_REDIS_PASSWORD_FILE`)
  are supported and fail closed if unreadable.
- The console keeps the token only in the tab's `sessionStorage`; the server
  never returns it in `/api/v1/config` (the field comes back empty and
  `token_configured` reports whether a secret exists).
- Configuration export (`/api/v1/config/export`) omits the token and the Redis
  password by default; `?secrets=1` is explicit and must be used with care.
- When applying a configuration from the console, the admin token and Redis
  password are preserved if their fields are submitted empty, preventing
  accidental lockout.
- Console responses send a restrictive `Content-Security-Policy`
  (`default-src 'self'`, no `unsafe-inline`), `X-Frame-Options: DENY`,
  `X-Content-Type-Options: nosniff`, `Referrer-Policy` and HSTS when TLS is on.
- Console CORS is closed by default (`admin.cors_origins` empty).
- The console is served from embedded assets, with no CDN and no third-party
  scripts.

### Data plane

- `visibility: private` routes require an authentication plugin on the route
  itself, on the service or globally. Configuration without authentication is
  rejected before going live.
- Authentication plugins: `key-auth`, `basic-auth`, `jwt` (HS/RS/ES and JWKS,
  optional `jti` revocation), `hmac-auth` (inbound verification/outbound
  signing with nonce anti-replay) and `mtls-auth`.
- `hide_credentials` removes the credential before forwarding to the upstream.
  Consumer identity headers are stripped from the incoming request, and trusted
  forwarded headers are only derived from `trusted_proxies`.
- `hmac-auth` enforces a time window (`clock_skew`), a nonce (`require_nonce`,
  default true), signs the body when configured and uses constant-time
  comparison.
- Traffic controls: `ip-acl`, `waf` (regex rules on path/query/header/UA),
  `request-validation` (JSON Schema subset), `idempotency` (replay with
  `Idempotency-Key`), `rate-limit` (local or atomic Redis EVAL), `concurrency-limit`
  and `circuit-breaker`.
- `response-redact` masks/removes/hashes JSON fields; `response-encryption`
  delivers RSA-OAEP-256 + AES-256-GCM; `response-signature` lets clients verify
  integrity.
- Optional TLS on listeners with configurable `min_version`, client mTLS via
  `client_ca` and revocation checking via `client_crl` (fail-closed for revoked
  certificates or expired CRL). Upstream TLS verification is configurable per
  service.

### Secrets and files

- Configuration is persisted atomically with `0600` permissions.
- Telemetry is written to a `0600` file with size-based rotation.
- Sensitive headers (`Authorization`, `Cookie`, `X-API-Key`,
  `X-Gateway-Signature`, etc.) are recorded as `[redacted]`; sensitive query
  parameters (`token`, `apikey`, `secret`, `password`, `signature`) are masked in
  the recorded path.
- The admin token can be rotated from the console or with
  `olhyctl token rotate`; the previous token stops working immediately.

### Availability

- Limits on body (`max_body_bytes`, `max_request_bytes`), headers and in-flight
  requests (`max_in_flight`).
- Per-service connect, read and write timeouts.
- Bounded retries with target re-selection; circuit breaker to avoid hammering a
  degraded target.
- Active/passive health checks with target ejection.
- Hot configuration apply is transactional: if the new configuration does not
  compile, the old one keeps serving.
- `SIGTERM`/`SIGINT` trigger a graceful shutdown within a configurable deadline.

## Safe operation

1. **Run the console on a private network.** `admin_listen` should bind to an
   internal interface or be reachable only through VPN/bastion. Do not expose
   `:8001` to the internet.
2. **Set the token through the environment** (`OLHY_ADMIN_TOKEN`), not in a
   versioned file. Use at least 32 random bytes.
3. **Use named tokens or OIDC with MFA** for the control plane and enable
   `admin.require_approval` for two-person configuration changes.
4. **Never commit** `config/gateway.yaml`, `.data/` or the private key used to
   decrypt responses.
5. **Configure `trusted_proxies`** only with your load balancer networks. Outside
   them, `X-Forwarded-For` is ignored.
6. **Use TLS** on the proxy and console in production. For client mTLS, set
   `client_ca` and the verification policy.
7. **Prefer Redis** for rate limit and cache when running more than one replica;
   without Redis, limits are per process.
8. **Protect the configuration file** with `0600` and a restricted directory.
   Whoever can write it controls the gateway.
9. **Treat telemetry as sensitive data**: it contains paths, client IPs and
   headers (even masked) and must have limited retention.
10. **Watch `/metrics`** and console errors; spikes in 401/429/502 indicate an
    attack, misconfiguration or a degraded upstream.

## Out of scope / known limitations

- There is no RBAC: a single admin token has full access.
- Local rate limit and cache are not shared across replicas.
- Cleartext HTTP/2 (h2c) is not supported; HTTP/2 only over TLS.
- Configuration is a file, not a database with change history/audit.
- There is no third-party plugin signature validation: plugins are compiled into
  the binary.

## Supported versions

The project has no public releases yet. Security fixes land on the main branch
and are announced in the changelog once versioning starts.
