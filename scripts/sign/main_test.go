// SPDX-License-Identifier: Apache-2.0
// Copyright 2024-2026 CloudSlash Contributors

package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParsePrivateKey_SeedAndFullKey(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	seedB64 := base64.StdEncoding.EncodeToString(priv.Seed())
	fullB64 := base64.StdEncoding.EncodeToString(priv)

	fromSeed, err := parsePrivateKey(seedB64)
	if err != nil {
		t.Fatalf("parsePrivateKey(seed): %v", err)
	}
	fromFull, err := parsePrivateKey(fullB64)
	if err != nil {
		t.Fatalf("parsePrivateKey(full): %v", err)
	}

	msg := []byte("canonical-manifest-bytes")
	sig1 := ed25519.Sign(fromSeed, msg)
	sig2 := ed25519.Sign(fromFull, msg)
	if !ed25519.Verify(pub, msg, sig1) || !ed25519.Verify(pub, msg, sig2) {
		t.Fatal("expected both seed and full key signatures to verify")
	}

	if _, err := parsePrivateKey("not-valid-base64!!!"); err == nil {
		t.Fatal("expected invalid base64 to fail")
	}
	if _, err := parsePrivateKey(base64.StdEncoding.EncodeToString([]byte("short"))); err == nil {
		t.Fatal("expected wrong key length to fail")
	}
}

func TestSignPluginJSON_RoundTripIdempotentAndTamper(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "plugin.json")
	raw := `{
  "schema_version": 2,
  "name": "cloudslash-plugin-demo",
  "version": "1.0.0",
  "type": "provider",
  "description": "Demo provider plugin",
  "capabilities": {"discovery": true},
  "settings": [{"key": "region", "env": "DEMO_REGION"}],
  "auth": {"summary": "Set DEMO_TOKEN", "env_vars": ["DEMO_TOKEN"]},
  "entrypoints": {"binary": {"command": "cloudslash-plugin-demo", "protocol": "grpc+goplugin"}},
  "assets": [{"platform": "linux/amd64", "url": "https://example.invalid/demo", "sha256": "` + strings.Repeat("a", 64) + `"}]
}
`
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}

	name, sig1, err := signManifestFile(path, priv)
	if err != nil {
		t.Fatalf("first signManifestFile: %v", err)
	}
	if name != "cloudslash-plugin-demo" {
		t.Fatalf("got name %q, want cloudslash-plugin-demo", name)
	}
	if err := verifyManifestFile(path, pub); err != nil {
		t.Fatalf("verifyManifestFile after sign: %v", err)
	}

	// Re-signing must clear the existing signature first and yield the exact same signature.
	_, sig2, err := signManifestFile(path, priv)
	if err != nil {
		t.Fatalf("second signManifestFile: %v", err)
	}
	if sig1 != sig2 {
		t.Fatalf("re-signing produced different signature: %q != %q", sig1, sig2)
	}

	// Tamper with a signed field (version); verification must fail.
	signedBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	tampered := strings.Replace(string(signedBytes), `"1.0.0"`, `"1.0.1"`, 1)
	if err := os.WriteFile(path, []byte(tampered), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := verifyManifestFile(path, pub); err == nil {
		t.Fatal("expected tampered plugin.json to fail signature verification")
	}
}

func TestSignManifestYAML_RoundTripAndTamper(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "manifest.yaml")
	raw := `name: cloudslash-plugin-demo
version: 0.1.0
description: Demo YAML plugin
provider: demo
license: Apache-2.0
capabilities:
  - discovery
`
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}

	_, sig1, err := signManifestFile(path, priv)
	if err != nil {
		t.Fatalf("signManifestFile(yaml): %v", err)
	}
	if err := verifyManifestFile(path, pub); err != nil {
		t.Fatalf("verifyManifestFile(yaml): %v", err)
	}

	// Re-signing updates in place idempotently.
	_, sig2, err := signManifestFile(path, priv)
	if err != nil {
		t.Fatalf("re-sign manifest.yaml: %v", err)
	}
	if sig1 != sig2 {
		t.Fatalf("YAML re-sign signature mismatch: %q != %q", sig1, sig2)
	}

	signedBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	tampered := strings.Replace(string(signedBytes), "0.1.0", "0.2.0", 1)
	if err := os.WriteFile(path, []byte(tampered), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := verifyManifestFile(path, pub); err == nil {
		t.Fatal("expected tampered manifest.yaml to fail verification")
	}
}

func TestUpdateRegistrySignature(t *testing.T) {
	dir := t.TempDir()
	regPath := filepath.Join(dir, "registry.json")
	reg := `{
  "schema_version": 1,
  "plugins": [
    {"name": "cloudslash-plugin-a", "version": "1.0.0", "artifacts": [{"sha256": "deadbeef"}]},
    {"name": "cloudslash-plugin-b", "version": "2.0.0", "artifacts": [{"sha256": "cafebabe"}]}
  ]
}
`
	if err := os.WriteFile(regPath, []byte(reg), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := updateRegistrySignature(regPath, "cloudslash-plugin-b", "SIG_B"); err != nil {
		t.Fatalf("updateRegistrySignature: %v", err)
	}
	if err := updateRegistrySignature(regPath, "missing-plugin", "SIG_X"); err == nil {
		t.Fatal("expected error for missing plugin entry")
	}

	data, err := os.ReadFile(regPath)
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Plugins []map[string]any `json:"plugins"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatal(err)
	}
	if _, hasSig := parsed.Plugins[0]["signature"]; hasSig {
		t.Fatal("did not expect plugin-a to be modified")
	}
	if got := parsed.Plugins[1]["signature"]; got != "SIG_B" {
		t.Fatalf("plugin-b signature = %v, want SIG_B", got)
	}
	arts := parsed.Plugins[1]["artifacts"].([]any)
	sha := arts[0].(map[string]any)["sha256"]
	if sha != "cafebabe" {
		t.Fatalf("plugin-b artifact sha256 mutated to %v", sha)
	}
}
