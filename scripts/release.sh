#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT_DIR"

VERSION="${VERSION:-$(git describe --tags --always --dirty 2>/dev/null || echo dev)}"
COMMIT_HASH="${COMMIT_HASH:-$(git rev-parse --short HEAD 2>/dev/null || echo unknown)}"
BUILD_TIME="${BUILD_TIME:-$(date -u +%Y-%m-%dT%H:%M:%SZ)}"
OUT_DIR="${OUT_DIR:-$ROOT_DIR/dist/release/$VERSION}"
TARGETS="${TARGETS:-linux/amd64 linux/arm64 darwin/arm64}"

LDFLAGS="-s -w \
  -X github.com/9Ashwin/vera/internal/version.Version=${VERSION} \
  -X github.com/9Ashwin/vera/internal/version.CommitHash=${COMMIT_HASH} \
  -X github.com/9Ashwin/vera/internal/version.BuildTime=${BUILD_TIME}"

rm -rf "$OUT_DIR"
mkdir -p "$OUT_DIR"

echo "==> Building decoupled frontend bundles (visitor & desk)"
(cd web && pnpm lint && pnpm check:i18n && pnpm typecheck && pnpm build:visitor && pnpm build:desk)
tar -czf "$OUT_DIR/vera-web-visitor-${VERSION}.tar.gz" -C web/dist-visitor .
tar -czf "$OUT_DIR/vera-web-desk-${VERSION}.tar.gz" -C web/dist-desk .

for target in $TARGETS; do
  GOOS="${target%/*}"
  GOARCH="${target#*/}"
  STAGE="$OUT_DIR/stage-${GOOS}-${GOARCH}"
  mkdir -p "$STAGE"

  echo "==> Building Go binaries for ${GOOS}/${GOARCH}"
  CGO_ENABLED=0 GOOS="$GOOS" GOARCH="$GOARCH" \
    go build -trimpath -ldflags "$LDFLAGS" -o "$STAGE/vera" ./cmd/vera
  CGO_ENABLED=0 GOOS="$GOOS" GOARCH="$GOARCH" \
    go build -trimpath -ldflags "$LDFLAGS" -o "$STAGE/sample-commerce" ./cmd/sample-commerce

  cp README.md README_CN.md CHANGELOG.md .env.example "$STAGE/"
  tar -czf "$OUT_DIR/vera-${VERSION}-${GOOS}-${GOARCH}.tar.gz" -C "$STAGE" .
  rm -rf "$STAGE"
done

echo "==> Generating SHA256SUMS.txt"
(
  cd "$OUT_DIR"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum *.tar.gz > SHA256SUMS.txt
  else
    shasum -a 256 *.tar.gz > SHA256SUMS.txt
  fi
)

echo "Release artifacts written to: $OUT_DIR"
ls -lh "$OUT_DIR"
