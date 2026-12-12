#!/usr/bin/env bash
# Builds both Paquidermus binaries (--no-vec: static only).
#   paquidermus      estático, CGO_ENABLED=0 (ncruces + FTS5, sin vectores)
#   paquidermus-vec  CGO + mattn/go-sqlite3 + FTS5 + sqlite-vec (necesita gcc)
set -euo pipefail
cd "$(dirname "$0")/.."
VERSION="${VERSION:-v0.5.1}"
COMMIT="${COMMIT:-$(git rev-parse --short HEAD 2>/dev/null || echo unknown)}"
LDF="-s -w -X main.version=$VERSION -X main.commit=$COMMIT"
# Licensed build: PQ_LICENSE_PUBKEY=<base64 vendor public key> (never the private key).
if [ -n "${PQ_LICENSE_PUBKEY:-}" ]; then
  LDF="$LDF -X paquidermus/internal/licencia.publicKeyB64=$PQ_LICENSE_PUBKEY"
fi
CGO_ENABLED=0 go build -trimpath -ldflags "$LDF" -o dist/paquidermus ./cmd/paquidermus
if [ "${1:-}" != "--no-vec" ] && [ "${1:-}" != "--sin-vec" ]; then
  M=$(go list -m -f '{{.Dir}}' github.com/mattn/go-sqlite3)
  CGO_ENABLED=1 CGO_CFLAGS="-I$PWD/build/cinclude -I$M" \
    go build -tags "vec sqlite_fts5" -trimpath -ldflags "$LDF" -o dist/paquidermus-vec ./cmd/paquidermus
fi
ls -la dist/
