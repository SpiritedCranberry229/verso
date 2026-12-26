#!/bin/sh
# Installa verso (finestra) e verso-tui (terminale) in ~/.local/bin, o nella cartella
# indicata come argomento, con la voce nel menu delle applicazioni.
set -e
cd "$(dirname "$0")"
dest="${1:-$HOME/.local/bin}"
case "$(uname -m)" in
  x86_64) arch=amd64 ;;
  aarch64|arm64) arch=arm64 ;;
  *) arch=nessuna ;;
esac
mkdir -p "$dest"
dest="$(cd "$dest" && pwd)"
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
ln -sf verso "$dest/verso-tui"

dati="${XDG_DATA_HOME:-$HOME/.local/share}"
for n in 48 128 256; do
  mkdir -p "$dati/icons/hicolor/${n}x$n/apps"
  cp "pacchetti/icone/$n.png" "$dati/icons/hicolor/${n}x$n/apps/verso.png"
done
mkdir -p "$dati/applications"
awk -v p="$dest/verso" '/^Exec=/ { print "Exec=\"" p "\" %f"; next } { print }' pacchetti/verso.desktop > "$dati/applications/verso.desktop"
command -v update-desktop-database >/dev/null && update-desktop-database -q "$dati/applications" || true

echo "Installati: $dest/verso (finestra) e $dest/verso-tui (terminale)"
case ":$PATH:" in *":$dest:"*) ;; *) echo "Aggiungi $dest al PATH per avviarli scrivendo verso o verso-tui." ;; esac
