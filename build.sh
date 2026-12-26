#!/bin/sh
# Rebuilds the binaries in dist/. With "release" it also makes the packages in release/.
set -e
cd "$(dirname "$0")"
mkdir -p dist
for a in amd64 arm64; do
  CGO_ENABLED=0 GOOS=linux GOARCH=$a go build -trimpath -ldflags="-s -w" -o "dist/verso-linux-$a" .
done
[ "$1" = release ] || exit 0
VERSION="$(sed -n 's/^const version = "\(.*\)"/\1/p' main.go)"
export VERSION
mkdir -p release
for a in amd64 arm64; do
  for p in deb rpm archlinux; do
    ARCH=$a go run github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.43.0 package -f packaging/nfpm.yaml -p $p -t release/
  done
  tar czf "release/verso-$VERSION-linux-$a.tar.gz" --transform "s,^,verso-$VERSION/," "dist/verso-linux-$a" install.sh packaging README.md LICENSE NOTICE
done
(cd release && sha256sum -- *"$VERSION"* > SHA256SUMS.txt)
