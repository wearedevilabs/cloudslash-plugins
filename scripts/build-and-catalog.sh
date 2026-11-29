#!/usr/bin/env bash
set -euo pipefail

# Builds all Go and script plugins in plugins/*/, computes SHA-256 checksums,
# and writes a machine-readable registry.json catalog for zero-config hosting
# via GitHub Releases.

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
DIST_DIR="${DIST_DIR:-$ROOT_DIR/dist}"
REPO="${GITHUB_REPOSITORY:-wearedevilabs/cloudslash-plugins}"
RELEASE_TAG="${RELEASE_TAG:-plugins-latest}"
TARGETS="${TARGETS:-linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64}"

rm -rf "$DIST_DIR"
mkdir -p "$DIST_DIR"

CATALOG_ENTRIES="[]"

for dir in "$ROOT_DIR"/plugins/*/; do
  [ -d "$dir" ] || continue
  name="$(basename "$dir")"
  version="0.1.0"
  description="CloudSlash plugin ($name)"

  if [ -f "$dir/manifest.yaml" ]; then
    v="$(grep -E '^version:' "$dir/manifest.yaml" | head -n1 | sed -E 's/^version:[[:space:]]*["'\'']?([^"'\'' ]+)["'\'']?.*/\1/' || true)"
    [ -n "$v" ] && version="$v"
    d="$(grep -E '^description:' "$dir/manifest.yaml" | head -n1 | sed -E 's/^description:[[:space:]]*["'\'']?(.*)["'\'']?$/\1/' | sed -E 's/["'\'']$//' || true)"
    [ -n "$d" ] && description="$d"
  fi

  artifacts="[]"

  if [ -f "$dir/go.mod" ]; then
    for target in $TARGETS; do
      goos="${target%/*}"
      goarch="${target#*/}"
      ext=""
      [ "$goos" = "windows" ] && ext=".exe"
      bin_name="${name}_${goos}_${goarch}${ext}"
      out_path="$DIST_DIR/$bin_name"

      echo "Building $name ($goos/$goarch)..."
      (
        cd "$dir"
        CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" go build -trimpath -ldflags="-s -w" -o "$out_path" .
      )
      sha="$(sha256sum "$out_path" | awk '{print $1}')"
      url="https://github.com/${REPO}/releases/download/${RELEASE_TAG}/${bin_name}"
      artifacts="$(jq -c \
        --arg os "$goos" \
        --arg arch "$goarch" \
        --arg filename "$bin_name" \
        --arg sha256 "$sha" \
        --arg url "$url" \
        '. + [{os: $os, arch: $arch, filename: $filename, sha256: $sha256, url: $url}]' <<<"$artifacts")"
    done
  else
    archive_name="${name}_script.tar.gz"
    out_path="$DIST_DIR/$archive_name"
    tar -czf "$out_path" -C "$ROOT_DIR/plugins" "$name"
    sha="$(sha256sum "$out_path" | awk '{print $1}')"
    url="https://github.com/${REPO}/releases/download/${RELEASE_TAG}/${archive_name}"
    artifacts="$(jq -c \
      --arg filename "$archive_name" \
      --arg sha256 "$sha" \
      --arg url "$url" \
      '. + [{os: "any", arch: "any", filename: $filename, sha256: $sha256, url: $url}]' <<<"$artifacts")"
  fi

  CATALOG_ENTRIES="$(jq -c \
    --arg name "$name" \
    --arg version "$version" \
    --arg description "$description" \
    --arg repo "https://github.com/${REPO}/tree/main/plugins/${name}" \
    --argjson artifacts "$artifacts" \
    '. + [{name: $name, version: $version, description: $description, source: $repo, artifacts: $artifacts}]' <<<"$CATALOG_ENTRIES")"
done

(
  cd "$DIST_DIR"
  sha256sum * > checksums.txt
)

jq -n \
  --arg repository "$REPO" \
  --arg release "$RELEASE_TAG" \
  --arg generated_at "$(date -u +"%Y-%m-%dT%H:%M:%SZ")" \
  --argjson plugins "$CATALOG_ENTRIES" \
  '{schema_version: 1, repository: $repository, release: $release, generated_at: $generated_at, plugins: $plugins}' \
  > "$DIST_DIR/registry.json"

cp "$DIST_DIR/registry.json" "$ROOT_DIR/registry.json"
echo "Catalog written to $ROOT_DIR/registry.json ($(jq '.plugins | length' "$ROOT_DIR/registry.json") plugins)"
