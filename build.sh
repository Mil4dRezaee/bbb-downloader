#!/bin/sh
set -eu
export CGO_ENABLED=0
mkdir -p dist
for pair in windows/amd64 linux/amd64 darwin/arm64 darwin/amd64 linux/arm64 windows/arm64; do
    export GOOS=${pair%/*} GOARCH=${pair#*/}
    name=bbb-$GOOS-$GOARCH
    if [ "$GOOS" = windows ]; then name=$name.exe; fi
    echo "Building $name"
    go build -trimpath -buildvcs=false -ldflags="-s -w" -o "dist/$name" .
done
(cd dist && sha256sum bbb-* > SHA256SUMS)
