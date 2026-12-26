#!/bin/sh
# Rigenera i binari pronti per x86_64 e ARM64
set -e
cd "$(dirname "$0")"
mkdir -p dist
for a in amd64 arm64; do
  CGO_ENABLED=0 GOOS=linux GOARCH=$a go build -trimpath -ldflags="-s -w" -o "dist/verso-linux-$a" .
done
