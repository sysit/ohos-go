#!/bin/sh
# Install a prebuilt ohos-go toolchain from GitHub Releases.
#
# Usage:
#   curl -fsSL https://raw.githubusercontent.com/sysit/ohos-go/main/ohos-go-install.sh | sh
#   sh ohos-go-install.sh [<tag>]          # e.g. v1.27.5-ohos
#
# Environment:
#   INSTALL_DIR  parent directory to extract into (default: $HOME)
#   FORCE=1      replace an existing install directory
set -eu

REPO=sysit/ohos-go
INSTALL_DIR="${INSTALL_DIR:-$HOME}"

case "$(uname -s)" in
  Darwin) host_os=darwin ;;
  Linux)  host_os=linux ;;
  *)
    echo "ohos-go-install: unsupported host OS '$(uname -s)'; prebuilt packages cover macOS arm64 and Linux amd64. Build from source instead: https://github.com/$REPO" >&2
    exit 1
    ;;
esac

case "$(uname -m)" in
  arm64|aarch64) host_arch=arm64 ;;
  x86_64|amd64)  host_arch=amd64 ;;
  *)
    echo "ohos-go-install: unsupported host arch '$(uname -m)'; prebuilt packages cover darwin-arm64 and linux-amd64. Build from source instead: https://github.com/$REPO" >&2
    exit 1
    ;;
esac

case "$host_os-$host_arch" in
  darwin-arm64|linux-amd64) host="$host_os-$host_arch" ;;
  *)
    echo "ohos-go-install: no prebuilt package for $host_os-$host_arch (available: darwin-arm64, linux-amd64); build from source instead: https://github.com/$REPO" >&2
    exit 1
    ;;
esac

for cmd in curl tar mktemp uname; do
  command -v "$cmd" >/dev/null 2>&1 || {
    echo "ohos-go-install: missing required command: $cmd" >&2
    exit 1
  }
done
if ! command -v sha256sum >/dev/null 2>&1 && ! command -v shasum >/dev/null 2>&1; then
  echo "ohos-go-install: need sha256sum or shasum to verify the download" >&2
  exit 1
fi

tag="${1:-}"
if [ -z "$tag" ]; then
  # Follow the /releases/latest redirect to avoid GitHub API rate limits.
  tag=$(curl -fsSL -o /dev/null -w '%{url_effective}' "https://github.com/$REPO/releases/latest" | sed 's|.*/tag/||')
  if [ -z "$tag" ] || [ "$tag" = "latest" ]; then
    echo "ohos-go-install: could not determine the latest release tag; pass one explicitly (e.g. v1.27.5-ohos)" >&2
    exit 1
  fi
fi
# Accept "1.27.5-ohos", "v1.27.5-ohos" or "go1.27.5-ohos".
case "$tag" in
  go*) tag="v${tag#go}" ;;
  v*)  ;;
  *)   tag="v$tag" ;;
esac

ver="go${tag#v}"                 # go1.27.5-ohos
asset="$ver-$host.tar.gz"
url="https://github.com/$REPO/releases/download/$tag"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT INT TERM

echo "ohos-go-install: downloading $asset from $tag"
curl -fsSL -o "$tmp/$asset" "$url/$asset"
curl -fsSL -o "$tmp/$asset.sha256" "$url/$asset.sha256"

if command -v sha256sum >/dev/null 2>&1; then
  (cd "$tmp" && sha256sum -c "$asset.sha256")
else
  (cd "$tmp" && shasum -a 256 -c "$asset.sha256")
fi

target="$INSTALL_DIR/$ver"
if [ -e "$target" ]; then
  if [ "${FORCE:-0}" != 1 ]; then
    echo "ohos-go-install: $target already exists (set FORCE=1 to replace)" >&2
    exit 1
  fi
  rm -rf "$target"
fi

mkdir -p "$INSTALL_DIR"
tar xzf "$tmp/$asset" -C "$INSTALL_DIR"
if [ ! -x "$target/bin/go" ]; then
  echo "ohos-go-install: unexpected archive layout: $target/bin/go missing" >&2
  exit 1
fi

"$target/bin/go" version
echo
echo "Installed to $target. Add it to PATH:"
echo "  export PATH=\"$target/bin:\$PATH\""
