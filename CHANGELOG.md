# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project adheres
to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [0.1.0] - 2026-12-05

First public release. The API and configuration are still pre-1.0 and may change
between minor versions.

### Added

- Declarative YAML/JSON configuration with `services`, top-level `routes`,
  `upstreams`, `consumers` and global/service/route/consumer plugins.
- Router matching by method, host (with wildcards), path (`/prefix`, `=/exact`,
  `~regex`), headers and priority, with `strip_path` and `preserve_host`.
- Balancers: round robin, weighted round robin, least connections, random,
  consistent hash and IP hash.
- Active and passive health checks with target ejection.
- Reverse proxy with retries, per-service timeouts, streaming, WebSockets and
  conditional response buffering.
- Plugins: `request-id`, `cors`, `ip-acl`, `key-auth`, `basic-auth`, `jwt`,
  `hmac-auth`, `mtls-auth`, `rate-limit`, `concurrency-limit`,
  `circuit-breaker`, `cache`, `response-redact`, `response-encryption` and
  `response-signature`.
- Outbound HMAC-SHA256 request signing and inbound signature verification.
- RSA-OAEP + AES-256-GCM response encryption and HMAC response signatures.
- Per-route response cache with TTL, in memory or Redis.
- Configurable response field anonymisation (`mask`, `remove`, `hash`).
- `visibility: private` enforcement: private routes require authentication
  before the configuration is accepted.
- Admin API with Bearer token authentication, constant-time comparison, login
  rate limiting and security headers.
- Embedded web console with token login, hot configuration editing and branding
  (title, logo, accent colour).
- Guided create, edit and delete dialogs for routes, services and consumers, with
  per-field validation and atomic hot apply.
- Live topology graph (consumers → routes → services → upstreams → targets) with
  drag, zoom, health state and an accessible text list.
- Collapsible console sidebar with the preference stored locally.
- Static bilingual landing page in `site/` with a pixel-art maned wolf guardian
  mascot, an interactive request simulator with pixel boats, an animated pixel
  neural network and a GitHub Pages workflow.
- Transactional hot reload with reference-counted snapshots.
- Atomic configuration persistence with `0600` permissions (disable with
  `-persist=false`).
- Error telemetry: ring buffer, rotating JSONL file, filters, summary and header
  sanitisation.
- Prometheus metrics at `/metrics`.
- `olhyctl` CLI for status, routes, services, upstreams, consumers, plugins,
  errors, configuration, UI branding and token rotation.
- TLS listeners with optional client mTLS and HTTP/2 over TLS.
- Docker image, Docker Compose example, Makefile and GitHub Actions CI.
- English documentation with a Brazilian Portuguese mirror.
