#!/usr/bin/env bash
set -euo pipefail
version=2.15.0
case "$(uname -s)" in Linux) platform=linux ;; *) echo 'Run this script inside Ubuntu/WSL.' >&2; exit 1 ;; esac
case "$(uname -m)" in x86_64) architecture=amd64 ;; aarch64|arm64) architecture=arm64 ;; *) echo 'Unsupported architecture' >&2; exit 1 ;; esac
archive="golangci-lint-${version}-${platform}-${architecture}.tar.gz"
checksums="golangci-lint-${version}-checksums.txt"
temporary="$(mktemp -d)"
trap 'rm -rf -- "$temporary"' EXIT
base="https://github.com/golangci/golangci-lint/releases/download/v${version}"
curl --proto '=https' --proto-redir '=https' --tlsv1.2 -fsSL "$base/$archive" -o "$temporary/$archive"
curl --proto '=https' --proto-redir '=https' --tlsv1.2 -fsSL "$base/$checksums" -o "$temporary/$checksums"
(cd "$temporary"; awk -v file="$archive" '$2 == file { print; found = 1 } END { if (!found) exit 1 }' "$checksums" | sha256sum -c -)
tar -xzf "$temporary/$archive" -C "$temporary"
mkdir -p "$HOME/.local/bin"
install -m 0755 "$temporary/golangci-lint-${version}-${platform}-${architecture}/golangci-lint" "$HOME/.local/bin/golangci-lint"
"$HOME/.local/bin/golangci-lint" version
printf '%s\n' 'If the command is not found in a new terminal, run: export PATH="$HOME/.local/bin:$PATH"'
