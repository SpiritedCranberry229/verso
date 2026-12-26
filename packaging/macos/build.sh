#!/bin/sh
# Makes release/verso-VERSION-macos.dmg, for Apple silicon and Intel. It needs a Mac.
set -e
cd "$(dirname "$0")/../.."
VERSION="$(sed -n 's/^const version = "\(.*\)"/\1/p' main.go)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
app="$work/disk/verso.app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources" release
for a in arm64 amd64; do
  CGO_ENABLED=0 GOOS=darwin GOARCH=$a go build -trimpath -ldflags="-s -w" -o "$work/verso-$a" .
done
lipo -create "$work/verso-arm64" "$work/verso-amd64" -output "$app/Contents/MacOS/verso"
sed "s/@VERSION@/$VERSION/" packaging/macos/Info.plist > "$app/Contents/Info.plist"
plutil -lint "$app/Contents/Info.plist"
cp LICENSE NOTICE packaging/macos/verso.icns packaging/THIRD-PARTY-LICENSES.txt "$app/Contents/Resources/"
codesign --force --sign - "$app"
codesign --verify --strict "$app"
ln -s /Applications "$work/disk/Applications"
hdiutil create -quiet -volname "verso $VERSION" -srcfolder "$work/disk" -format UDZO -ov "release/verso-$VERSION-macos.dmg"
