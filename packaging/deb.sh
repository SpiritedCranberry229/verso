#!/bin/sh
# Makes dist/verso_VERSION_ARCH.deb with dpkg-deb alone: the same files and
# dependencies as nfpm.yaml, for who wants a package without the release tools.
set -e
cd "$(dirname "$0")/.."
A="$(dpkg --print-architecture)"; V="$(sed -n 's/^const version = "\(.*\)"/\1/p' main.go).0"
R="$(mktemp -d)"; trap 'rm -rf "$R"' EXIT
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$R/verso" .
install -Dm755 "$R/verso" "$R/p/usr/bin/verso"
install -Dm644 packaging/verso.desktop "$R/p/usr/share/applications/verso.desktop"
for s in 48 128 256; do install -Dm644 "packaging/icons/$s.png" "$R/p/usr/share/icons/hicolor/${s}x$s/apps/verso.png"; done
install -d "$R/p/usr/share/doc/verso" "$R/p/DEBIAN"
install -m644 LICENSE NOTICE packaging/THIRD-PARTY-LICENSES.txt "$R/p/usr/share/doc/verso/"
cat > "$R/p/DEBIAN/control" <<C
Package: verso
Version: $V
Architecture: $A
Maintainer: verso <noreply@github.com>
Homepage: https://github.com/SpiritedCranberry229/verso
Depends: mpv, vim | vim-gtk3 | vim-nox | neovim, audacious, ffmpeg, poppler-utils
Recommends: librsvg2-bin, xdg-utils, fontconfig
Suggests: 7zip | p7zip-full
Section: utils
Priority: optional
Description: The file manager where every file has a back.
 Videos, music, text, pictures and PDF files open inside its window,
 through mpv, Audacious, vim and Poppler.
C
chmod -R u=rwX,go=rX "$R/p"
dpkg-deb --root-owner-group -b "$R/p" "${1:-dist}/verso_${V}_$A.deb"
