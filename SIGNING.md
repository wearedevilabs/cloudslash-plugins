# Plugin Signing Guide

CloudSlash Core refuses to execute unsigned plugins unless you pass `--allow-unsigned` or verify them via a registry install lockfile. This guide explains how maintainers sign official plugin releases in `wearedevilabs/cloudslash-plugins` so users can run signed plugins **without** `--allow-unsigned`.

## How Manifest Signing Works

`scripts/sign` signs the exact canonical JSON wire format verified by CloudSlash Core (`pkg/engine/plugin/verify.go`):

- **`plugin.json` (manifest v2):** Parsed into `ManifestV2` (mirroring Core's `sdk/manifest.Manifest` struct field order and JSON tags, including `settings` and `auth`), `signature` is cleared to `""`, marshaled with `json.Marshal`, and signed with **Ed25519**. The base64 signature is written back to `"signature"`.
- **`manifest.yaml` (legacy):** Parsed identically to Core's `parseLegacyYAML` into `CorePluginManifest` (with `Raw: nil`, `Type: "scanner"`, normalized/sorted capabilities), `signature` cleared, marshaled with `json.Marshal`, and signed with **Ed25519**.

> **Important:** CloudSlash Core's `LoadManifest` currently reads `signature` **only** from `plugin.json` (manifest v2). Plugins distributed for signature-verified installs without `--allow-unsigned` should include a `plugin.json`. `manifest.yaml` signing is supported by `scripts/sign` for forward compatibility.

## Key Format

`PLUGIN_SIGNING_KEY` accepts standard base64 (`base64.StdEncoding`) containing either:

- a **32-byte Ed25519 private key seed** (recommended; emitted by `scripts/sign -keygen`), or
- a **64-byte Go `crypto/ed25519` private key** (`seed || public key`).

`CLOUDSLASH_REGISTRY_PUBLIC_KEY` is the standard base64 encoding of the matching **32-byte Ed25519 public key**.

## Maintainer Setup (One-Time)

### 1. Generate an Ed25519 keypair

Run this locally on a trusted machine (never commit the private key):

```bash
cd scripts/sign
go run . -keygen
```

Output format:

```text
PLUGIN_SIGNING_KEY=<base64-32-byte-seed>
CLOUDSLASH_REGISTRY_PUBLIC_KEY=<base64-32-byte-public-key>
```

### 2. Add `PLUGIN_SIGNING_KEY` to GitHub Secrets

1. Open `wearedevilabs/cloudslash-plugins` → **Settings** → **Secrets and variables** → **Actions**.
2. Click **New repository secret**.
3. Name: `PLUGIN_SIGNING_KEY`
4. Value: paste the base64 seed from step 1.

When `PLUGIN_SIGNING_KEY` is **not** set, `.github/workflows/release-plugins.yml` emits a `::warning::` annotation and skips Ed25519 manifest signing so releases do not fail unexpectedly.

### 3. Configure the public key in CloudSlash Core

End users and CI can trust plugins signed by this key by setting:

```bash
export CLOUDSLASH_REGISTRY_PUBLIC_KEY="<base64-32-byte-public-key>"
cs plugin install <plugin-name>
cs scan
```

For official CloudSlash Core releases, pin the same base64 public key at build time (for example via Core's `DefaultRegistryPublicKey` ldflag once configured in Core's release build) and publish the public key in the repository release notes / docs so users can verify it out of band.

## Local Signing & Verification

```bash
# Sign a plugin manifest (and optionally update registry.json)
cd scripts/sign
PLUGIN_SIGNING_KEY="<base64-seed>" \
  go run . -manifest ../../plugins/cloudslash-plugin-aws/plugin.json \
           -registry ../../registry.json

# Verify a signed manifest
CLOUDSLASH_REGISTRY_PUBLIC_KEY="<base64-public-key>" \
  go run . -verify -manifest ../../plugins/cloudslash-plugin-aws/plugin.json
```

Re-signing an already-signed manifest clears the existing `signature` field first, so signing is deterministic and idempotent.

## Keyless Artifact Provenance (Sigstore Cosign)

In addition to Ed25519 manifest signatures, `.github/workflows/release-plugins.yml` uses GitHub Actions OIDC (`id-token: write`) and `sigstore/cosign-installer` to generate keyless `.sigstore.json` signature bundles for published binaries and archives via `cosign sign-blob --yes`. This step is non-blocking so transient transparency-log outages do not prevent plugin releases.

Verify a downloaded release artifact with Cosign:

```bash
cosign verify-blob \
  --bundle cloudslash-plugin-aws_linux_amd64.sigstore.json \
  --certificate-identity-regexp "^https://github.com/wearedevilabs/cloudslash-plugins/" \
  --certificate-oidc-issuer "https://token.actions.githubusercontent.com" \
  cloudslash-plugin-aws_linux_amd64
```
