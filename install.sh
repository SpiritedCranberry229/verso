#!/bin/sh
# Installs verso in ~/.local/bin, or in the folder given as argument, with its
# entry in the application menu.
set -e
cd "$(dirname "$0")"
dest="${1:-$HOME/.local/bin}"
case "$(uname -m)" in
  x86_64) arch=amd64 ;;
  aarch64|arm64) arch=arm64 ;;
  *) arch=none ;;
esac
mkdir -p "$dest"
dest="$(cd "$dest" && pwd)"
tmp="$dest/.verso.new"
if [ -f "dist/verso-linux-$arch" ]; then
  cp "dist/verso-linux-$arch" "$tmp"
elif command -v go >/dev/null; then
  CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$tmp" .
else
  echo "No binary for $(uname -m): install Go and try again." >&2
  exit 1
fi
chmod 755 "$tmp"
mv "$tmp" "$dest/verso"
# left by verso 1.1, whose terminal version no longer exists
if [ "$(readlink "$dest/verso-tui")" = verso ]; then rm "$dest/verso-tui"; fi

data="${XDG_DATA_HOME:-$HOME/.local/share}"
for n in 48 128 256; do
  mkdir -p "$data/icons/hicolor/${n}x$n/apps"
  cp "packaging/icons/$n.png" "$data/icons/hicolor/${n}x$n/apps/verso.png"
done
mkdir -p "$data/applications"
awk -v p="$dest/verso" '/^Exec=/ { print "Exec=\"" p "\" %f"; next } { print }' packaging/verso.desktop > "$data/applications/verso.desktop"
command -v update-desktop-database >/dev/null && update-desktop-database -q "$data/applications" || true

echo "Installed: $dest/verso"
case ":$PATH:" in *":$dest:"*) ;; *) echo "Add $dest to PATH to start it by typing verso." ;; esac
missing=
for p in mpv vim audacious ffmpeg pdftoppm rsvg-convert; do
  command -v $p >/dev/null || missing="$missing $p"
done
[ -z "$missing" ] || echo "To open everything inside verso, also install:$missing (pdftoppm is in poppler-utils)"
