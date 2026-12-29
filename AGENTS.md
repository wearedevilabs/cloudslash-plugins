# AGENTS.md

Concise contract for AI coding agents authoring or updating plugins in `wearedevilabs/cloudslash-plugins`.

## Repository Rules

- **License:** Everything in this repo is **Apache-2.0** (see `LICENSE` and `NOTICE`). CloudSlash Core is licensed separately under AGPL-3.0. Include this header at the top of every `.go` file:
  ```go
  // SPDX-License-Identifier: Apache-2.0
  // Copyright 2024-2026 CloudSlash Contributors
  ```
- **Naming:** Place each plugin at `plugins/cloudslash-plugin-<provider>/` using **lowercase** only (for both directory name, `manifest.yaml` `name`, Go module suffix, and binary entrypoint).
- **No secrets or binaries:** Never commit API keys, tokens, real account IDs, compiled binaries, or `.env` files.
- **No fabricated costs or fake safety:** Report `cost_monthly: 0` (or `cost_known: false`) when pricing is not backed by real API data. Read-only plugins must fail closed on mutations (`ApplyQuarantine` returns `Success: false` + error; `CheckReversibility` returns `Safe: false`).

## `manifest.yaml` Schema

Core parses `manifest.yaml` (or `manifest.yml`, or v2 `plugin.json`). Required/supported fields:

```yaml
name: "cloudslash-plugin-<provider>"   # required, lowercase
version: "0.1.0"                       # semver string
description: "Short read-only scanner description"
author: "Your Name"
license: "Apache-2.0"
provider: "<provider>"                 # string or {name: ...}
entrypoint: "./cloudslash-plugin-<provider>"  # Go plugins
capabilities:
  - "discovery"                        # list of strings or map[string]bool
supported_regions:
  - "us-east-1"                        # optional
auth: {}                               # optional sdkmanifest.AuthSpec
settings: []                           # optional []sdkmanifest.Setting
```

Additional metadata used by the catalog/registry and reference AWS plugin: `type`, `tags`, `cloudslash_min_version`, `permissions`, `repository`.

`scripts/build-and-catalog.sh` reads `version:` and `description:` from `manifest.yaml` and builds either a Go binary matrix (if `go.mod` exists) or a `<name>_script.tar.gz` archive (otherwise).

## Script Plugin Runtime Contract (`runtime/script`)

A script plugin lives in `plugins/cloudslash-plugin-<name>/` with `manifest.yaml` and one executable script named `scan.py` (run via `python3`), `scan.sh` (`bash`), `scan.js` (`node`), or `scan` (direct exec), checked in that order.

- **Config input:** Every key/value in `ScanRequest.Config` is passed as env var `CLOUDSLASH_<UPPERCASE_KEY>=<value>` (in addition to inherited `os.Environ()`).
- **Timeout:** 10 minutes per scan.
- **Output (`stdout`):** Single JSON object, exit code `0`. Diagnostics go to `stderr`; non-zero exit fails the scan.

```json
{
  "provider": "myprovider",
  "account": "stable-account-id",
  "resources": [
    {
      "id": "res-123",
      "type": "instance",
      "service": "compute",
      "region": "us-east-1",
      "cost_monthly": 0,
      "is_waste": false,
      "waste_reason": "",
      "risk_score": 0,
      "suggested_action": "",
      "projected_savings_usd": 0,
      "tags": {"env": "prod"},
      "properties": {"status": "stopped"}
    }
  ],
  "findings": []
}
```

Defaults when omitted: `provider` → `"script"`, `account` → `"local"`, `service` → `"resource"`, `region` → `"global"`. Every resource **must** include non-empty `id` and `type`. Duplicate canonical CRNs are deduplicated silently by the runtime. `cost_known` is set to `cost_monthly > 0`, and `pb.Node.Cost` is set to `cost_monthly`. Resources with `is_waste: true` emit a `*pb.Finding`; optional top-level `findings[]` entries resolve by `crn` or `resource_id` and override/enrich inline findings without duplicates (unknown `resource_id` or invalid `crn` fails closed).

Script plugins are strictly read-only (`ApplyQuarantine` always errors, `CheckReversibility` returns `Safe: false`). See `examples/stale-files/` for a minimal example.

## Go Plugin SDK Contract

Use `github.com/wearedevilabs/cloudslash-plugin-sdk v1.0.0` and `github.com/hashicorp/go-plugin`. See `plugins/cloudslash-plugin-linode/` for a minimal read-only starter and `plugins/cloudslash-plugin-aws/` for the full reference implementation.

- Implement `pb.ProviderServer` (embed `pb.UnimplementedProviderServer`):
  - `Handshake` → `&pb.HandshakeResponse{Compatible: true, PluginVersion: "<semver>"}`
  - `GetMetadata` → `PluginName`, `PluginVersion`, `ProviderName`, `Capabilities`
  - `PreflightCheck` → verify credentials/reachability; return `Ok: false` with actionable `Error` on failure (do not return gRPC error for auth checks)
  - `Scan` → stream `*pb.ScanResponse` batches containing `*pb.Node{Crn: crn.New(provider, region, service, kind, account, id).String(), Properties: jsonBytes}`. Validate CRNs with `crn.Parse`, bound request timeouts and response sizes, preserve API errors, and reject pagination cycles/duplicates rather than reporting partial inventory as complete.
  - `ApplyQuarantine` / `CheckReversibility` → implement only when safe and reversible; otherwise return `Success: false` + error and `Safe: false`.
- Serve via:
  ```go
  plugin.Serve(&plugin.ServeConfig{
      HandshakeConfig: shared.Handshake,
      Plugins:         map[string]plugin.Plugin{"provider": &shared.ProviderPlugin{Impl: &Provider{}}},
      GRPCServer:      plugin.DefaultGRPCServer,
  })
  ```

## Validation & CI

- **Go plugins:** `cd plugins/cloudslash-plugin-<name> && go build ./... && go test ./...` (matches `.github/workflows/ci.yml` which builds every directory under `plugins/*/`).
- **Script plugins & examples:** Run `./scripts/test-examples.sh` to validate all script-plugin examples (`stale-files`, `openai-usage`, `anthropic-usage`, `github-actions`, `saas-seats-csv`, `idle-gpus`) offline against synthetic fixtures. New examples must use Python stdlib only, support offline fixture mode (`CLOUDSLASH_FIXTURE_PATH` or `CLOUDSLASH_CSV_PATH`), and never fabricate costs (`cost_monthly: 0` when unknown).
- **Manifest signing:** `cd scripts/sign && go build ./... && go test ./...`. Matches Core's `manifestCanonical` Ed25519 format; see [SIGNING.md](SIGNING.md).
- **Core CLI validation:** Run `cs plugin verify` in the plugin directory (checks manifest schema, binary existence/checksum, and required fields). CI also runs `cs plugin validate` when `cs` is installed on the runner (Core PR adds `cs plugin validate`). Test end-to-end loading with `cs plugin dev` or `cs scan --allow-unsigned`.
- **Whitespace / catalog:** Run `git diff --check`. Do not hand-edit `registry.json` SHA-256 hashes; `.github/workflows/release-plugins.yml` cross-compiles artifacts, publishes `plugins-latest`, signs manifests (when `PLUGIN_SIGNING_KEY` is configured), and regenerates `registry.json` on merge to `main`.
