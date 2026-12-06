## Summary

<!-- What problem does this change solve? One paragraph. -->

## Type of change

- [ ] Bug fix
- [ ] New feature
- [ ] New plugin
- [ ] Configuration / admin API contract change
- [ ] Performance
- [ ] Documentation
- [ ] Refactor (no behaviour change)

## How to test

<!-- Commands, config or steps a reviewer can run. -->

```bash
go test ./...
```

## Checklist

- [ ] `gofmt -w .` run
- [ ] `go vet ./...` passes
- [ ] `go test ./...` passes
- [ ] `go test -race ./...` passes when concurrency is involved
- [ ] Tests added/updated for the new behaviour
- [ ] `README.md` and `config/gateway.example.yaml` updated if the contract changed
- [ ] No secret, token or private key added to the repository
- [ ] New admin route requires authentication
- [ ] New private route requires an authentication plugin
- [ ] Console change follows `DESIGN.md`

## Related issues

<!-- Closes #123 -->
