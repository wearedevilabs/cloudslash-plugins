// SPDX-License-Identifier: Apache-2.0
// Copyright 2024-2026 CloudSlash Contributors

// Command sign generates Ed25519 keypairs and signs CloudSlash plugin manifests
// (plugin.json v2 or legacy manifest.yaml) using the exact canonical JSON wire
// format verified by CloudSlash Core's pkg/engine/plugin/verify.go.
//
// Private key format (PLUGIN_SIGNING_KEY env var):
//   - Standard base64 encoding of either:
//     * a 32-byte Ed25519 private key seed (recommended; output by -keygen), or
//     * a 64-byte Go crypto/ed25519 private key (seed || public key).
//
// Note: Core's LoadManifest currently reads signature only from plugin.json
// (manifest v2). manifest.yaml signing is supported here for forward
// compatibility and records `signature: <base64>` using Core's PluginManifest
// canonical JSON form, but plugins distributed for verified installs should
// ship a signed plugin.json.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// The types below mirror CloudSlash-Core/cloudslash/sdk/manifest/manifest.go
// and CloudSlash-Core/cloudslash/pkg/engine/plugin/manifest.go verbatim (field
// names, order, types, and JSON tags) so json.Marshal produces byte-identical
// canonical output for Core's manifestCanonical().

type Person struct {
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
}

type CapabilityContract struct {
	Version      string   `json:"version"`
	Effect       string   `json:"effect"`
	Environments []string `json:"environments"`
}

type ConnectionOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type ConnectionField struct {
	Key         string             `json:"key"`
	Label       string             `json:"label"`
	Description string             `json:"description,omitempty"`
	Type        string             `json:"type"`
	Required    bool               `json:"required,omitempty"`
	Secret      bool               `json:"secret,omitempty"`
	Generated   bool               `json:"generated,omitempty"`
	Placeholder string             `json:"placeholder,omitempty"`
	Options     []ConnectionOption `json:"options,omitempty"`
}

type ConnectionMethod struct {
	ID           string            `json:"id"`
	Label        string            `json:"label"`
	Description  string            `json:"description,omitempty"`
	Flow         string            `json:"flow"`
	Environments []string          `json:"environments"`
	Fields       []ConnectionField `json:"fields,omitempty"`
}

type Setting struct {
	Key         string `json:"key" yaml:"key"`
	Description string `json:"description,omitempty" yaml:"description,omitempty"`
	Env         string `json:"env,omitempty" yaml:"env,omitempty"`
	Required    bool   `json:"required,omitempty" yaml:"required,omitempty"`
}

type AuthMethod struct {
	Type     string   `json:"type" yaml:"type"`
	Label    string   `json:"label" yaml:"label"`
	LoginCmd string   `json:"login_cmd,omitempty" yaml:"login_cmd,omitempty"`
	CheckCmd string   `json:"check_cmd,omitempty" yaml:"check_cmd,omitempty"`
	EnvVar   string   `json:"env_var,omitempty" yaml:"env_var,omitempty"`
	Scopes   []string `json:"scopes,omitempty" yaml:"scopes,omitempty"`
	DocsURL  string   `json:"docs_url,omitempty" yaml:"docs_url,omitempty"`
}

type AuthSpec struct {
	Summary string       `json:"summary,omitempty" yaml:"summary,omitempty"`
	EnvVars []string     `json:"env_vars,omitempty" yaml:"env_vars,omitempty"`
	Methods []AuthMethod `json:"methods,omitempty" yaml:"methods,omitempty"`
}

type PermissionSet struct {
	Read   []string `json:"read,omitempty"`
	Mutate []string `json:"mutate,omitempty"`
}

type PermissionDocument struct {
	ID       string `json:"id"`
	Provider string `json:"provider"`
	Format   string `json:"format"`
	Content  string `json:"content"`
}

type BinaryEntrypoint struct {
	Command  string `json:"command"`
	Protocol string `json:"protocol,omitempty"`
}

type HostedEntrypoint struct {
	Endpoint string `json:"endpoint"`
	Protocol string `json:"protocol"`
}

type Entrypoints struct {
	Binary   *BinaryEntrypoint `json:"binary,omitempty"`
	Hosted   *HostedEntrypoint `json:"hosted,omitempty"`
	Policies string            `json:"policies,omitempty"`
}

type Asset struct {
	Platform  string `json:"platform"`
	URL       string `json:"url"`
	SHA256    string `json:"sha256"`
	SizeBytes int64  `json:"size_bytes,omitempty"`
}

type PolicyProfile struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	Schema  string `json:"schema"`
	URL     string `json:"url"`
	SHA256  string `json:"sha256"`
}

// ManifestV2 mirrors CloudSlash Core's sdkmanifest.Manifest.
type ManifestV2 struct {
	SchemaVersion        int                           `json:"schema_version"`
	Name                 string                        `json:"name"`
	Version              string                        `json:"version"`
	Type                 string                        `json:"type"`
	Description          string                        `json:"description,omitempty"`
	Author               *Person                       `json:"author,omitempty"`
	Homepage             string                        `json:"homepage,omitempty"`
	Tags                 []string                      `json:"tags,omitempty"`
	CloudSlashMinVersion string                        `json:"cloudslash_min_version,omitempty"`
	Source               string                        `json:"source,omitempty"`
	Capabilities         map[string]bool               `json:"capabilities,omitempty"`
	CapabilityContracts  map[string]CapabilityContract `json:"capability_contracts,omitempty"`
	Connections          []ConnectionMethod            `json:"connections,omitempty"`
	Settings             []Setting                     `json:"settings,omitempty" yaml:"settings,omitempty"`
	Auth                 *AuthSpec                     `json:"auth,omitempty" yaml:"auth,omitempty"`
	Permissions          map[string]PermissionSet      `json:"permissions,omitempty"`
	PermissionDocuments  []PermissionDocument          `json:"permission_documents,omitempty"`
	Entrypoints          *Entrypoints                  `json:"entrypoints,omitempty"`
	Assets               []Asset                       `json:"assets,omitempty"`
	PolicyProfiles       []PolicyProfile               `json:"policy_profiles,omitempty"`
	Signature            string                        `json:"signature,omitempty"`
}

// CoreCapability mirrors pkg/engine/plugin.Capability.
type CoreCapability struct {
	Name         string
	Version      string
	Effect       string
	Environments []string
	Deprecated   bool
}

// CorePluginManifest mirrors pkg/engine/plugin.PluginManifest for legacy
// manifest.yaml canonicalization when Raw is nil.
type CorePluginManifest struct {
	Raw                  *ManifestV2 `json:"-"`
	Name                 string
	Version              string
	Type                 string
	Author               string
	License              string
	Description          string
	Tags                 []string
	CloudSlashMinVersion string
	SupportedTargets     []string
	Provider             struct {
		Name    string
		Regions []string
	}
	Capabilities struct {
		Items []CoreCapability
	}
	Auth        *AuthSpec
	Settings    []Setting
	Permissions map[string]map[string][]string
	Signature   string
}

func parsePrivateKey(b64 string) (ed25519.PrivateKey, error) {
	cleaned := strings.TrimSpace(b64)
	if cleaned == "" {
		return nil, errors.New("PLUGIN_SIGNING_KEY is empty")
	}
	raw, err := base64.StdEncoding.DecodeString(cleaned)
	if err != nil {
		return nil, fmt.Errorf("decode PLUGIN_SIGNING_KEY base64: %w", err)
	}
	switch len(raw) {
	case ed25519.SeedSize:
		return ed25519.NewKeyFromSeed(raw), nil
	case ed25519.PrivateKeySize:
		return ed25519.PrivateKey(raw), nil
	default:
		return nil, fmt.Errorf("PLUGIN_SIGNING_KEY must decode to %d-byte seed or %d-byte private key (got %d bytes)",
			ed25519.SeedSize, ed25519.PrivateKeySize, len(raw))
	}
}

func parsePublicKey(b64 string) (ed25519.PublicKey, error) {
	cleaned := strings.TrimSpace(b64)
	if cleaned == "" {
		return nil, errors.New("public key is empty")
	}
	raw, err := base64.StdEncoding.DecodeString(cleaned)
	if err != nil {
		return nil, fmt.Errorf("decode public key base64: %w", err)
	}
	if len(raw) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("public key must decode to %d bytes (got %d bytes)", ed25519.PublicKeySize, len(raw))
	}
	return ed25519.PublicKey(raw), nil
}

func canonicalPluginJSON(data []byte) (canonical []byte, pluginName string, sig string, err error) {
	var m ManifestV2
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, "", "", fmt.Errorf("parse plugin.json: %w", err)
	}
	if m.Name == "" {
		return nil, "", "", errors.New("plugin.json: missing name")
	}
	sig = m.Signature
	m.Signature = ""
	canonical, err = json.Marshal(&m)
	if err != nil {
		return nil, "", "", fmt.Errorf("marshal canonical plugin.json: %w", err)
	}
	return canonical, m.Name, sig, nil
}

func canonicalLegacyYAML(data []byte) (canonical []byte, pluginName string, sig string, err error) {
	var y struct {
		Name             string    `yaml:"name"`
		Version          string    `yaml:"version"`
		Description      string    `yaml:"description"`
		Author           string    `yaml:"author"`
		License          string    `yaml:"license"`
		Provider         any       `yaml:"provider"`
		Capabilities     any       `yaml:"capabilities"`
		SupportedRegions []string  `yaml:"supported_regions"`
		Auth             *AuthSpec `yaml:"auth"`
		Settings         []Setting `yaml:"settings"`
		Signature        string    `yaml:"signature"`
	}
	if err := yaml.Unmarshal(data, &y); err != nil {
		return nil, "", "", fmt.Errorf("parse manifest.yaml: %w", err)
	}
	if y.Name == "" {
		return nil, "", "", errors.New("manifest.yaml: missing name")
	}

	pm := &CorePluginManifest{
		Name:        y.Name,
		Version:     y.Version,
		Type:        "scanner",
		Author:      y.Author,
		License:     y.License,
		Description: y.Description,
		Auth:        y.Auth,
		Settings:    y.Settings,
		Signature:   "",
	}
	switch pv := y.Provider.(type) {
	case string:
		pm.Provider.Name = pv
	case map[string]any:
		if n, ok := pv["name"].(string); ok {
			pm.Provider.Name = n
		}
	}
	pm.Provider.Regions = y.SupportedRegions

	var caps []string
	switch cv := y.Capabilities.(type) {
	case []any:
		for _, c := range cv {
			if s, ok := c.(string); ok {
				caps = append(caps, s)
			}
		}
	case map[string]any:
		for k, v := range cv {
			if b, ok := v.(bool); ok && b {
				caps = append(caps, k)
			}
		}
		sort.Strings(caps)
	}
	seen := map[string]bool{}
	for _, c := range caps {
		if c == "scan" {
			c = "discovery"
		}
		if !seen[c] {
			seen[c] = true
			pm.Capabilities.Items = append(pm.Capabilities.Items, CoreCapability{Name: c, Version: "*"})
		}
	}
	if len(pm.Capabilities.Items) == 0 {
		pm.Capabilities.Items = []CoreCapability{{Name: "discovery", Version: "*"}}
	}

	canonical, err = json.Marshal(pm)
	if err != nil {
		return nil, "", "", fmt.Errorf("marshal canonical manifest.yaml: %w", err)
	}
	return canonical, pm.Name, y.Signature, nil
}

func isYAMLPath(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".yaml" || ext == ".yml"
}

func canonicalManifestBytes(path string, data []byte) ([]byte, string, string, error) {
	if isYAMLPath(path) {
		return canonicalLegacyYAML(data)
	}
	return canonicalPluginJSON(data)
}

func writeJSONSignature(data []byte, sigB64 string) ([]byte, error) {
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse JSON for signature write: %w", err)
	}
	raw["signature"] = sigB64
	out, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode signed JSON: %w", err)
	}
	return append(out, '\n'), nil
}

func writeYAMLSignature(data []byte, sigB64 string) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parse YAML for signature write: %w", err)
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("manifest.yaml root must be a YAML mapping")
	}
	root := doc.Content[0]
	updated := false
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == "signature" {
			root.Content[i+1].Kind = yaml.ScalarNode
			root.Content[i+1].Tag = "!!str"
			root.Content[i+1].Style = yaml.DoubleQuotedStyle
			root.Content[i+1].Value = sigB64
			updated = true
			break
		}
	}
	if !updated {
		root.Content = append(root.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "signature"},
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Style: yaml.DoubleQuotedStyle, Value: sigB64},
		)
	}
	var buf strings.Builder
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return nil, fmt.Errorf("encode signed YAML: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("close YAML encoder: %w", err)
	}
	return []byte(buf.String()), nil
}

func signManifestFile(path string, priv ed25519.PrivateKey) (pluginName string, sigB64 string, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", "", fmt.Errorf("read manifest %s: %w", path, err)
	}
	canonical, name, _, err := canonicalManifestBytes(path, data)
	if err != nil {
		return "", "", err
	}
	sig := ed25519.Sign(priv, canonical)
	sigB64 = base64.StdEncoding.EncodeToString(sig)

	var out []byte
	if isYAMLPath(path) {
		out, err = writeYAMLSignature(data, sigB64)
	} else {
		out, err = writeJSONSignature(data, sigB64)
	}
	if err != nil {
		return "", "", err
	}

	info, err := os.Stat(path)
	perm := os.FileMode(0o644)
	if err == nil {
		perm = info.Mode().Perm()
	}
	if err := os.WriteFile(path, out, perm); err != nil {
		return "", "", fmt.Errorf("write signed manifest %s: %w", path, err)
	}
	return name, sigB64, nil
}

func verifyManifestFile(path string, pub ed25519.PublicKey) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read manifest %s: %w", path, err)
	}
	canonical, _, sigB64, err := canonicalManifestBytes(path, data)
	if err != nil {
		return err
	}
	if strings.TrimSpace(sigB64) == "" {
		return fmt.Errorf("manifest %s has no signature", path)
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(sigB64))
	if err != nil {
		return fmt.Errorf("decode manifest signature: %w", err)
	}
	if !ed25519.Verify(pub, canonical, sig) {
		return fmt.Errorf("signature verification failed for %s", path)
	}
	return nil
}

func updateRegistrySignature(registryPath, pluginName, sigB64 string) error {
	data, err := os.ReadFile(registryPath)
	if err != nil {
		return fmt.Errorf("read registry %s: %w", registryPath, err)
	}
	var reg map[string]any
	if err := json.Unmarshal(data, &reg); err != nil {
		return fmt.Errorf("parse registry %s: %w", registryPath, err)
	}
	pluginsRaw, ok := reg["plugins"].([]any)
	if !ok {
		return fmt.Errorf("registry %s has no plugins array", registryPath)
	}
	found := false
	for _, item := range pluginsRaw {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if name, _ := entry["name"].(string); name == pluginName {
			entry["signature"] = sigB64
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("plugin %q not found in registry %s", pluginName, registryPath)
	}
	out, err := json.MarshalIndent(reg, "", "  ")
	if err != nil {
		return fmt.Errorf("encode registry %s: %w", registryPath, err)
	}
	return os.WriteFile(registryPath, append(out, '\n'), 0o644)
}

func main() {
	keygen := flag.Bool("keygen", false, "generate a new Ed25519 signing keypair and print base64 values")
	manifestPath := flag.String("manifest", "", "path to plugin.json or manifest.yaml to sign or verify")
	registryPath := flag.String("registry", "", "optional path to registry.json to update the matching entry's signature field")
	pluginNameFlag := flag.String("plugin-name", "", "override plugin name when updating registry.json (defaults to manifest name)")
	verifyMode := flag.Bool("verify", false, "verify manifest signature instead of signing")
	pubKeyFlag := flag.String("pubkey", "", "base64 Ed25519 public key for -verify (defaults to CLOUDSLASH_REGISTRY_PUBLIC_KEY)")
	flag.Parse()

	if *keygen {
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: generate Ed25519 keypair: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("PLUGIN_SIGNING_KEY=%s\n", base64.StdEncoding.EncodeToString(priv.Seed()))
		fmt.Printf("CLOUDSLASH_REGISTRY_PUBLIC_KEY=%s\n", base64.StdEncoding.EncodeToString(pub))
		return
	}

	if strings.TrimSpace(*manifestPath) == "" {
		fmt.Fprintln(os.Stderr, "error: -manifest is required (or use -keygen)")
		flag.Usage()
		os.Exit(1)
	}

	if *verifyMode {
		pubB64 := *pubKeyFlag
		if strings.TrimSpace(pubB64) == "" {
			pubB64 = os.Getenv("CLOUDSLASH_REGISTRY_PUBLIC_KEY")
		}
		pub, err := parsePublicKey(pubB64)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
		if err := verifyManifestFile(*manifestPath, pub); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("verified %s\n", *manifestPath)
		return
	}

	priv, err := parsePrivateKey(os.Getenv("PLUGIN_SIGNING_KEY"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	name, sigB64, err := signManifestFile(*manifestPath, priv)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	if strings.TrimSpace(*registryPath) != "" {
		targetName := strings.TrimSpace(*pluginNameFlag)
		if targetName == "" {
			targetName = name
		}
		if err := updateRegistrySignature(*registryPath, targetName, sigB64); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
	}

	fmt.Printf("signed %s (%s)\n", name, *manifestPath)
}
