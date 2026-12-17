#!/bin/sh
# Installs omk, the Open Model Kit CLI, on macOS and Linux.
#   curl -fsSL https://raw.githubusercontent.com/openmodelkit/openmodelkit/main/install.sh | sh
# Options (environment): OMK_VERSION (default: latest), OMK_INSTALL_DIR (default: ~/.local/bin).
set -eu

repo="openmodelkit/openmodelkit"
dir="${OMK_INSTALL_DIR:-$HOME/.local/bin}"

case "$(uname -s)" in
  Darwin) os=darwin ;;
  Linux) os=linux ;;
  *) echo "omk: unsupported system $(uname -s); on Windows use install.ps1" >&2; exit 1 ;;
esac
case "$(uname -m)" in
  arm64|aarch64) arch=arm64 ;;
  x86_64|amd64) arch=amd64 ;;
  *) echo "omk: unsupported architecture $(uname -m)" >&2; exit 1 ;;
esac

version="${OMK_VERSION:-}"
if [ -z "$version" ]; then
  version=$(curl -fsSL "https://api.github.com/repos/$repo/releases/latest" | sed -n 's/.*"tag_name": *"v\{0,1\}\([^"]*\)".*/\1/p' | head -n 1)
fi
[ -n "$version" ] || { echo "omk: could not find the latest release" >&2; exit 1; }
version="${version#v}"

archive="omk_${version}_${os}_${arch}.tar.gz"
base="https://github.com/$repo/releases/download/v$version"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

echo "Downloading omk $version for $os/$arch..."
curl -fsSL -o "$tmp/$archive" "$base/$archive"
curl -fsSL -o "$tmp/checksums.txt" "$base/checksums.txt"

expected=$(grep " $archive\$" "$tmp/checksums.txt" | cut -d ' ' -f 1)
if command -v sha256sum >/dev/null 2>&1; then
  actual=$(sha256sum "$tmp/$archive" | cut -d ' ' -f 1)
else
  actual=$(shasum -a 256 "$tmp/$archive" | cut -d ' ' -f 1)
fi
if [ -z "$expected" ] || [ "$expected" != "$actual" ]; then
  echo "omk: checksum mismatch for $archive" >&2
  exit 1
fi

tar -xzf "$tmp/$archive" -C "$tmp" omk
mkdir -p "$dir"
mv "$tmp/omk" "$dir/omk"
chmod +x "$dir/omk"
echo "Installed $("$dir/omk" version | head -n 1) in $dir/omk"
# So that typing omk works in the next terminal: add the folder to the shell's startup file once.
case ":$PATH:" in
  *":$dir:"*) ;;
  *)
    line="export PATH=\"$dir:\$PATH\""
    case "$(basename "${SHELL:-sh}")" in
      zsh) rc="$HOME/.zshrc" ;;
      bash) if [ "$os" = darwin ]; then rc="$HOME/.bash_profile"; else rc="$HOME/.bashrc"; fi ;;
      fish) rc="$HOME/.config/fish/config.fish"; line="fish_add_path $dir" ;;
      *) rc="$HOME/.profile" ;;
    esac
    if ! grep -qsF "$dir" "$rc"; then
      mkdir -p "$(dirname "$rc")"
      printf '\n# omk\n%s\n' "$line" >> "$rc"
      echo "Added $dir to your PATH in $rc."
    fi
    echo "Open a new terminal, then try: omk run <user>/<kit>"
    ;;
esac
