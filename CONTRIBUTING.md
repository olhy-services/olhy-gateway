# Contributing

**English** · [Português](CONTRIBUTING.pt-BR.md)

Thanks for your interest. Olhy Gateway is open source (MIT) and accepts
contributions from anyone: bug fixes, new plugins, documentation improvements,
configuration examples or security review.

## Before opening an issue

- Search for an existing issue on the same subject.
- For a vulnerability, **do not** open a public issue: follow
  [`SECURITY.md`](SECURITY.md).
- Include version/commit, operating system, minimal configuration (without
  secrets), what you expected and what happened.

## Pull request flow

1. Fork and create a branch from `main`.
2. Write code in the existing style (idiomatic Go, errors with context, no
   `panic` on the data plane).
3. Add a test for the new behaviour. Proxy integration tests live in
   `internal/proxy`; admin in `internal/admin`; telemetry in
   `internal/telemetry`.
4. Run:

   ```bash
   gofmt -w .
   go vet ./...
   go test ./...
   go test -race ./...
   ```

5. Update `README.md` and `config/gateway.example.yaml` if the contract changed
   (configuration field, admin API route, plugin header).
6. Open the PR describing the problem, the solution and how to test it.

## Code rules

- One binary, no external runtime dependency beyond optional Redis.
- Do not introduce a new dependency without justifying it in the PR.
- Secrets never in logs, tests, examples or error messages.
- Invalid configuration must fail while building the snapshot, not at request
  time.
- A new admin API route requires authentication; a new `private` route requires an
  authentication plugin.
- Console UI changes follow [`DESIGN.md`](DESIGN.md): no emoji, no decorative
  gradient, one accent colour, loading/empty/error states.
- Compatibility: the project has no legacy to preserve. If a contract is wrong,
  change it and update every consumer in the same task.

## Commits

Short imperative messages, scoped when it helps:

```text
proxy: fix timeout on streaming response
plugins: add redis cache with per-route ttl
docs: document outbound hmac signing
```

## License

By contributing, you agree that your contribution is licensed under the project's
MIT license.
