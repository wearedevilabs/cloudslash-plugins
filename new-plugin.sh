#!/usr/bin/env bash
# Usage: ./new-plugin.sh <name> [python|bash|node|go|ts|wasm]
# Delegates to `cs plugin create` when available and supporting --lang;
# otherwise falls back to scaffolding a local script plugin.
set -euo pipefail

name=${1:?usage: ./new-plugin.sh <name> [python|bash|node|go|ts|wasm]}
lang=${2:-python}

if command -v cs >/dev/null 2>&1 && cs plugin create --help 2>&1 | grep -q -- '--lang'; then
  case "$lang" in
    python|go|ts|wasm)
      echo "Deprecation notice: ./new-plugin.sh is deprecated; use 'cs plugin create $name --lang $lang' directly." >&2
      exec cs plugin create "$name" --lang "$lang"
      ;;
    node)
      echo "Deprecation notice: ./new-plugin.sh is deprecated; delegating 'node' to 'cs plugin create $name --lang ts' (or use 'cs plugin create' directly)." >&2
      exec cs plugin create "$name" --lang ts
      ;;
    *)
      echo "Deprecation notice: ./new-plugin.sh is deprecated; 'cs plugin create' supports go, python, ts, or wasm. Falling back to local script scaffold for '$lang'." >&2
      ;;
  esac
fi

case "$lang" in
  python|bash|node) ;;
  *)
    echo "error: unsupported fallback language '$lang' (install 'cs' for go/ts/wasm, or use python|bash|node)" >&2
    exit 1
    ;;
esac

dest="$HOME/.cloudslash/plugins/cloudslash-plugin-$name"
mkdir -p "$dest"
here="$(cd "$(dirname "$0")" && pwd)"
(cd "$here/runtime/script" && go build -o "$dest/cloudslash-plugin-$name" .)
printf "name: cloudslash-plugin-%s\nversion: 0.1.0\ndescription: My %s plugin\nlicense: Apache-2.0\nprovider: %s\ncapabilities: [discovery]\n" "$name" "$name" "$name" > "$dest/manifest.yaml"
case $lang in
  python)
    printf "#!/usr/bin/env python3\nimport json\nprint(json.dumps({\"provider\":\"%s\",\"account\":\"me\",\"resources\":[{\"id\":\"example-1\",\"type\":\"disk\",\"service\":\"storage\",\"region\":\"us-east-1\",\"cost_monthly\":0}]}))\n" "$name" > "$dest/scan.py"
    chmod +x "$dest/scan.py"
    ;;
  bash)
    printf "#!/usr/bin/env bash\necho '{\"provider\":\"%s\",\"account\":\"me\",\"resources\":[{\"id\":\"example-1\",\"type\":\"disk\",\"cost_monthly\":0}]}'\n" "$name" > "$dest/scan.sh"
    chmod +x "$dest/scan.sh"
    ;;
  node)
    printf "#!/usr/bin/env node\nconsole.log(JSON.stringify({provider:\"%s\",account:\"me\",resources:[{id:\"example-1\",type:\"disk\",cost_monthly:0}]}))\n" "$name" > "$dest/scan.js"
    chmod +x "$dest/scan.js"
    ;;
esac
echo "Created $dest — edit its scan script, then run: cs scan --allow-unsigned"
