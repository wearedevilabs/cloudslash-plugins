# Contributing to CloudSlash Plugins

Thank you for contributing to **CloudSlash Plugins**! Every plugin in this repository is licensed under **Apache-2.0** so teams can build and share integrations for any cloud, SaaS, database, or internal platform without touching CloudSlash Core (which remains AGPL-3.0).

## Choose a Plugin Type

| Type | Best for | Language | Capabilities |
| :--- | :--- | :--- | :--- |
| **Script plugin** | Fast read-only discovery, internal APIs, SaaS seat/cost audits | Python, Bash, Node.js, or any executable | Read-only discovery |
| **Go plugin** | High-throughput pagination, typed SDKs, optional quarantine/remediation | Go (`cloudslash-plugin-sdk` v1.0.0) | Discovery, preflight, optional remediation |

See [`plugins/cloudslash-plugin-aws`](plugins/cloudslash-plugin-aws) for the full reference implementation (discovery + remediation), [`plugins/cloudslash-plugin-linode`](plugins/cloudslash-plugin-linode) for a clean read-only Go starter, and [`examples/stale-files`](examples/stale-files) for a minimal Python script plugin.

## Option 1: Write a Script Plugin

1. Scaffold and install locally using the bundled runtime (`runtime/script`):

   ```bash
   ./new-plugin.sh myplatform python   # or: bash | node
   ```

   This builds `runtime/script` into `~/.cloudslash/plugins/cloudslash-plugin-myplatform/`, writes `manifest.yaml`, and creates `scan.py` (or `scan.sh` / `scan.js`).

2. Implement your scan script. Configuration passed to the plugin is forwarded as uppercase `CLOUDSLASH_<KEY>` environment variables. Print a single JSON object to `stdout` and exit `0`:

   ```json
   {
     "provider": "myplatform",
     "account": "acct-id",
     "resources": [
       {
         "id": "disk-1",
         "type": "disk",
         "service": "storage",
         "region": "us-east-1",
         "cost_monthly": 12.5,
         "tags": {"env": "prod"},
         "properties": {"size_gb": 100}
       }
     ]
   }
   ```

   - `id` and `type` are required on every resource.
   - `service` defaults to `"resource"`, `region` defaults to `"global"`, `provider` defaults to `"script"`, and `account` defaults to `"local"`.
   - Write errors/diagnostics to `stderr` and exit non-zero on failure. Do not fabricate costs; omit `cost_monthly` or set `0` if pricing is unknown.

3. Test locally:

   ```bash
   python3 ~/.cloudslash/plugins/cloudslash-plugin-myplatform/scan.py | jq .
   cloudslash scan --allow-unsigned
   ```

4. To contribute it to this repo, place `manifest.yaml` and your `scan.py`/`scan.sh`/`scan.js` (and a short `README.md` documenting required env vars and read-only scopes) under `plugins/cloudslash-plugin-<name>/`. Use lowercase directory and plugin names.

## Option 2: Write a Go Plugin

1. Scaffold via CloudSlash CLI or copy `plugins/cloudslash-plugin-linode` as a minimal read-only starting point:

   ```bash
   cs plugin create my-platform
   cd cloudslash-plugin-my-platform
   ```

2. Place the plugin under `plugins/cloudslash-plugin-<name>/` (lowercase) with:
   - `go.mod` depending on `github.com/wearedevilabs/cloudslash-plugin-sdk v1.0.0` and `github.com/hashicorp/go-plugin`
   - `manifest.yaml` with `name`, `version`, `description`, `provider`, `license: "Apache-2.0"`, `entrypoint`, and `capabilities`
   - `main.go` serving `shared.Handshake` and `shared.ProviderPlugin` over gRPC
   - Unit tests (`*_test.go`) covering pagination, error handling, and identity construction without calling live APIs
   - `README.md` documenting required credentials, least-privilege read-only scopes, rate limits, and API references

3. Add the Apache-2.0 SPDX header to every `.go` file:

   ```go
   // SPDX-License-Identifier: Apache-2.0
   // Copyright 2024-2026 CloudSlash Contributors
   ```

4. Handle read-only plugins honestly:
   - Return `Success: false` with a clear error from `ApplyQuarantine`.
   - Return `Safe: false` from `CheckReversibility`.
   - Never fabricate cost estimates; leave costs explicitly unknown when the API does not provide them.

## Testing & Verification Locally

Before opening a PR:

```bash
# Build and test Go plugins
cd plugins/cloudslash-plugin-<name>
go build ./...
go test ./...

# Test the manifest signing tool
cd scripts/sign
go build ./...
go test ./...

# Validate all example script plugins offline
./scripts/test-examples.sh

# Validate formatting and whitespace
git diff --check

# Optional: verify the full multi-platform build and catalog generation
./scripts/build-and-catalog.sh
```

If you have CloudSlash Core installed, you can also test loading and verification with `cs plugin dev`, `cs plugin verify` (and `cs plugin validate` once released in Core), and `cs scan --allow-unsigned`. See [SIGNING.md](SIGNING.md) for how official releases are signed so users can run plugins without `--allow-unsigned`.

## Opening a Pull Request

1. Fork the repository and create a branch from `main` (e.g., `feat/plugin-digitalocean`).
2. Keep each PR focused on one plugin or improvement.
3. Never commit compiled binaries, `.env` files, tokens, or real account identifiers.
4. Fill out the pull request template with what you changed and how you tested it.
5. On merge to `main`, `.github/workflows/release-plugins.yml` automatically cross-compiles artifacts, generates SHA-256 checksums, publishes them to GitHub Releases (`plugins-latest`), and updates `registry.json`.

## License & Developer Certificate of Origin (DCO)

By submitting a contribution to `cloudslash-plugins`, you agree that your contribution will be licensed under the [Apache License, Version 2.0](LICENSE) (see [NOTICE](NOTICE)).

Please certify you have the right to submit your code under Apache-2.0 (DCO). You may sign off your commits with `git commit -s`:

```text
Signed-off-by: Your Name <your@email.com>
```

Note that [CloudSlash Core](https://github.com/wearedevilabs/CloudSlash-Core) is maintained separately under AGPL-3.0.
