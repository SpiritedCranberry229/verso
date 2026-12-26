#!/bin/sh
# Installa verso in ~/.local/bin (o nella cartella indicata come argomento)
set -e
cd "$(dirname "$0")"
dest="${1:-$HOME/.local/bin}"
case "$(uname -m)" in
  x86_64) arch=amd64 ;;
  aarch64|arm64) arch=arm64 ;;
  *) arch=nessuna ;;
esac
mkdir -p "$dest"
tmp="$dest/.verso.nuovo"
if [ -f "dist/verso-linux-$arch" ]; then
  cp "dist/verso-linux-$arch" "$tmp"
elif command -v go >/dev/null; then
  CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$tmp" .
else
  echo "Nessun binario pronto per $(uname -m): installa Go e riprova." >&2
  exit 1
fi
chmod 755 "$tmp"
mv "$tmp" "$dest/verso"
echo "Installato: $dest/verso"
case ":$PATH:" in *":$dest:"*) ;; *) echo "Aggiungi $dest al PATH per avviarlo scrivendo verso." ;; esac
