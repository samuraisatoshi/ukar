#!/usr/bin/env bash
# Cross-platform build for ukar-core. Pure Go (CGO_ENABLED=0) → trivial
# cross-compile from any host. Produces one single-file binary per target.
set -euo pipefail

APP=ukar-core
PKG=./cmd/ukar-core
VERSION="${1:-${VERSION:-dev}}"
LDFLAGS="-s -w -X main.version=${VERSION}"
OUT_DIR="dist"

targets=(
  "darwin amd64"
  "darwin arm64"
  "windows amd64"
  "linux amd64"
  "linux arm64"
)

echo "Building ${APP} ${VERSION} (CGO_ENABLED=0)"
for t in "${targets[@]}"; do
  read -r os arch <<<"$t"
  out="${OUT_DIR}/${os}-${arch}/${APP}"
  [ "$os" = "windows" ] && out="${out}.exe"
  echo "  -> ${os}/${arch}"
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" \
    go build -mod=mod -trimpath -ldflags="${LDFLAGS}" -o "$out" "$PKG"
done

# macOS universal binary: only when lipo is available (host macOS). On a Linux
# container lipo is absent — the per-arch darwin binaries above are still built;
# the universal merge is verified on macOS.
if command -v lipo >/dev/null 2>&1; then
  echo "  -> darwin/universal (lipo)"
  lipo -create -output "${OUT_DIR}/${APP}-macos-universal" \
    "${OUT_DIR}/darwin-amd64/${APP}" "${OUT_DIR}/darwin-arm64/${APP}"
else
  echo "  -- skipping universal binary (lipo not found; non-macOS host)"
fi

echo "Done. Artifacts in ${OUT_DIR}/"
