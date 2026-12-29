# CloudSlash Plugins

Open-source plugins and starter runtimes for [CloudSlash Core](https://github.com/wearedevilabs/CloudSlash-Core).

CloudSlash Core is strictly provider-agnostic. Plugins run out of process over gRPC (built on the Apache-2.0 `github.com/wearedevilabs/cloudslash-plugin-sdk` v1.0.0) so you can connect any cloud, cluster, database, or internal platform without touching Core.

## Write a Plugin in 5 Minutes

### Any language (Python, Bash, or Node.js)

```bash
# Scaffold and install a script plugin into ~/.cloudslash/plugins/
./new-plugin.sh myplatform python

# Edit scan.py to print JSON:
# {"provider":"myplatform","account":"acct","resources":[{"id":"disk-1","type":"disk","service":"storage","region":"us-east-1","cost_monthly":12.5}]}

cloudslash scan --allow-unsigned
```

The script runtime (`runtime/script`) executes `scan.py`, `scan.sh`, `scan.js`, or `scan` next to the binary, forwards configuration via `CLOUDSLASH_<KEY>` environment variables, and streams the JSON resources to Core. See [`examples/stale-files`](examples/stale-files) for a working example.

### Compiled Go plugin (Discovery + Remediation)

```bash
cs plugin create my-platform
cd cloudslash-plugin-my-platform
cs plugin dev
cs scan --allow-unsigned
```

## What Can Be a Plugin?

Anything that can emit a JSON object on `stdout` (`provider`, `account`, `resources[]`) can be a CloudSlash plugin — not just cloud APIs. Every example below is read-only, uses zero third-party dependencies, and ships with offline fixtures validated by `./scripts/test-examples.sh`:

| Example | What it scans | Waste / cost surfaced |
| :--- | :--- | :--- |
| [`examples/stale-files`](examples/stale-files) | Local filesystem (`CLOUDSLASH_ROOT`) | Large files untouched for 90+ days |
| [`examples/openai-usage`](examples/openai-usage) | OpenAI Organization Costs API (`CLOUDSLASH_OPENAI_ADMIN_KEY`) | Monthly USD spend per project and line item |
| [`examples/anthropic-usage`](examples/anthropic-usage) | Anthropic Cost Report Admin API (`CLOUDSLASH_ANTHROPIC_ADMIN_KEY`) | Monthly USD spend per workspace and model |
| [`examples/github-actions`](examples/github-actions) | GitHub Actions billing & runners (`CLOUDSLASH_GITHUB_TOKEN`, `CLOUDSLASH_GITHUB_ORG`) | Minute breakdown plus offline/idle self-hosted runners |
| [`examples/saas-seats-csv`](examples/saas-seats-csv) | Generic SaaS seat export CSV (`CLOUDSLASH_CSV_PATH`) | Inactive or never-used seats with exact monthly license cost |
| [`examples/idle-gpus`](examples/idle-gpus) | Local NVIDIA GPUs via `nvidia-smi` (`CLOUDSLASH_MIN_UTIL_PCT`) | Low-utilization GPUs (with optional `CLOUDSLASH_GPU_HOURLY_COST`) |

Try any example offline without credentials:

```bash
./scripts/test-examples.sh
```

## Included Plugins

| Plugin | Status | Capabilities |
| :--- | :--- | :--- |
| [`plugins/cloudslash-plugin-aws`](plugins/cloudslash-plugin-aws) | Reference implementation | Discovery, least-privilege IAM manifest, remediation |
| [`plugins/cloudslash-plugin-azure`](plugins/cloudslash-plugin-azure) | Community starter | Read-only discovery |
| [`plugins/cloudslash-plugin-gcp`](plugins/cloudslash-plugin-gcp) | Community starter | Read-only discovery |
| [`plugins/cloudslash-plugin-k8s`](plugins/cloudslash-plugin-k8s) | Community starter | Read-only discovery |
| [`plugins/cloudslash-plugin-linode`](plugins/cloudslash-plugin-linode) | Community starter | Read-only discovery |
| [`plugins/cloudslash-plugin-postgres`](plugins/cloudslash-plugin-postgres) | Scaffold | Template ready to implement |

AWS is our full reference implementation showing both scanning and safe remediation. The other plugins are open community starters — PRs for remediation, richer resource coverage, or brand-new providers are welcome.

## Auto-Hosting & Signing New Plugins

Every plugin placed under `plugins/<plugin-name>/` with a `manifest.yaml` is automatically built and hosted when merged to `main`:

1. Add your Go plugin (with `go.mod` + `manifest.yaml`) or script plugin (`scan.py`/`scan.sh`/`scan.js` + `manifest.yaml`) under `plugins/`.
2. Open a pull request. CI verifies every plugin compiles cleanly, tests `scripts/sign`, and runs `./scripts/test-examples.sh`.
3. On merge to `main`, `.github/workflows/release-plugins.yml` cross-compiles binaries for Linux, macOS, and Windows, computes SHA-256 checksums, signs manifests with Ed25519 (when `PLUGIN_SIGNING_KEY` is configured) plus keyless Sigstore Cosign bundles, publishes them to GitHub Releases (`plugins-latest`), and updates `registry.json` automatically.

See [SIGNING.md](SIGNING.md) for Ed25519 key setup, signature verification, and Cosign provenance details.

You can also run the exact same pipeline locally:

```bash
./scripts/build-and-catalog.sh
```

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for how to author a script or Go plugin, test it locally, and submit a pull request. AI coding agents should read [AGENTS.md](AGENTS.md). Participation is governed by our [Code of Conduct](CODE_OF_CONDUCT.md).

## License

Licensed under the [Apache License, Version 2.0](LICENSE) (see [NOTICE](NOTICE)). Note that [CloudSlash Core](https://github.com/wearedevilabs/CloudSlash-Core) remains licensed separately under AGPL-3.0.
