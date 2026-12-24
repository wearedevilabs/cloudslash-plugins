## Summary

<!-- Briefly describe what this PR adds, fixes, or changes. -->

## Type of Change

- [ ] New plugin (script or Go)
- [ ] Enhancement to an existing plugin
- [ ] Bug fix
- [ ] Documentation / community / CI

## Checklist

- [ ] Directory and plugin name are lowercase (`plugins/cloudslash-plugin-<name>/`)
- [ ] `manifest.yaml` is valid and declares `license: "Apache-2.0"`
- [ ] New `.go` files include the Apache-2.0 SPDX header
- [ ] Read-only plugins return `Success: false` for `ApplyQuarantine` and `Safe: false` for `CheckReversibility`
- [ ] No secrets, tokens, compiled binaries, or real account IDs are committed
- [ ] Costs are only reported when backed by real API data (otherwise explicitly unknown / `0`)
- [ ] `README.md` documents required env vars, least-privilege read-only scopes, and API references
- [ ] Contributions are submitted under Apache-2.0 (see [CONTRIBUTING.md](../CONTRIBUTING.md))

## Verification

<!-- Paste commands run and results (e.g., `go build ./...`, `go test ./...`, `git diff --check`, sample script JSON output with synthetic/redacted IDs). -->
