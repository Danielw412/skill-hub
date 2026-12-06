#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
mkdir -p dist
version=${VERSION:-$(git describe --tags --always --dirty 2>/dev/null || echo dev)}
for platform in linux windows; do
  for arch in amd64 arm64; do
    name=skillhub-$platform-$arch
    if [ "$platform" = windows ]; then name=$name.exe; fi
    CGO_ENABLED=0 GOOS="$platform" GOARCH="$arch" go build -trimpath -buildvcs=false -ldflags="-s -w -X main.version=$version" -o "dist/$name" .
  done
done
(cd dist && sha256sum skillhub-linux-* skillhub-windows-*.exe > SHA256SUMS)

