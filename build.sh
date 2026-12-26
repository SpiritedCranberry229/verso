#!/bin/sh
# Rigenera i binari in dist/. Con "release" prepara anche i pacchetti in release/.
set -e
cd "$(dirname "$0")"
mkdir -p dist
for a in amd64 arm64; do
  CGO_ENABLED=0 GOOS=linux GOARCH=$a go build -trimpath -ldflags="-s -w" -o "dist/verso-linux-$a" .
done
[ "$1" = release ] || exit 0
VERSIONE="$(sed -n 's/^const version = "\(.*\)"/\1/p' main.go)"
export VERSIONE
mkdir -p release
for a in amd64 arm64; do
  for p in deb rpm archlinux; do
    ARCH=$a go run github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.43.0 package -f pacchetti/nfpm.yaml -p $p -t release/
  done
  tar czf "release/verso-$VERSIONE-linux-$a.tar.gz" --transform "s,^,verso-$VERSIONE/," "dist/verso-linux-$a" install.sh pacchetti README.md
done
(cd release && sha256sum -- *"$VERSIONE"* > SHA256SUMS.txt)
