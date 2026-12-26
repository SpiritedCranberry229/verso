# verso

Il gestore di file in cui ogni file ha un retro. Premi **Tab** e il file si gira: dietro c'è una cartolina con posizione, dimensione, date, permessi, etichette e note.

| Comando | Dove si apre |
|---|---|
| `verso` | in una finestra, con i bordi del tuo sistema: i file si trascinano da e verso le altre applicazioni |
| `verso-tui` | nel terminale, anche via SSH |

È lo stesso programma, con le stesse funzioni e la stessa configurazione. Per ora solo Linux (x86_64 e ARM64).

## Installazione

Il repository è privato, quindi serve prima l'accesso a GitHub (una volta sola per macchina, con [GitHub CLI](https://cli.github.com)):

```bash
gh auth login
```

Poi scarica il pacchetto adatto dalla pagina [Releases](https://github.com/SpiritedCranberry229/verso/releases), oppure da terminale.

Debian, Ubuntu, Mint:

```bash
gh release download -R SpiritedCranberry229/verso -p "*_$(dpkg --print-architecture).deb" && sudo apt install ./verso_*.deb
```

Fedora, openSUSE (qui `dnf`; con openSUSE `zypper install --allow-unsigned-rpm`):

```bash
gh release download -R SpiritedCranberry229/verso -p "*.$(uname -m).rpm" && sudo dnf install ./verso-*.rpm
```

Arch:

```bash
gh release download -R SpiritedCranberry229/verso -p "*-$(uname -m).pkg.tar.zst" && sudo pacman -U verso-*.pkg.tar.zst
```

Qualunque distribuzione, senza `sudo` (mette tutto in `~/.local`, voce di menu compresa):

```bash
gh repo clone SpiritedCranberry229/verso && ./verso/install.sh
```

Se hai usato quest'ultimo modo, per aggiornare, dalla cartella `verso`:

```bash
git pull && ./install.sh
```

Per restare, all'uscita dal terminale, nella cartella in cui eri arrivato, aggiungi al tuo `~/.bashrc` o `~/.zshrc`:

```bash
eval "$(verso --init bash)"
```

e avvia la versione da terminale con `v`. Con fish: `verso --init fish | source`.

## La finestra

- Trascina i file fuori per darli a un'altra applicazione, o da fuori su una cartella di verso. Da fuori verso copia; se il programma di partenza chiede di spostare (di solito con Maiusc), sposta. Verso l'esterno propone la copia, con Maiusc lo spostamento; alcuni gestori di file decidono da soli. I file dentro un archivio vanno prima estratti.
- `Ctrl` `+`, `-`, `0`: dimensione del testo. `Ctrl+V` in un campo incolla testo, `Ctrl+Maiusc+V` ovunque.
- Editor, shell e programmi da terminale si aprono nel terminale del desktop (o in quello indicato da `TERMINAL`).
- È una finestra X11: su Wayland passa da XWayland, che i desktop principali hanno già.

## ArtCraft

Se sono installate, le app [ArtCraft](https://getartcraft.com) hanno la precedenza sui programmi predefiniti: i PDF si aprono con PdfCraft, i documenti con WordCraft, i fogli con GridCraft, le presentazioni con DeckCraft, le immagini con PhotoCraft, i RAW con LightCraft, SVG e AI con VectorCraft, i video con FilmCraft, l'audio con SoundCraft, i caratteri con FontCraft, i modelli 3D con TextureCraft, DXF e DWG con CADCraft. Quelle non installate non cambiano nulla. Pagine web e testi restano ai programmi di sempre. Si spegne e riaccende con `/artcraft`.

## Le due modalità

|  | Base | Avanzata |
|---|---|---|
| Aspetto | icone grandi e pulsanti | elenco, permessi, stato git, pannello dei dettagli |
| Lettere | saltano al file che inizia così | tasti rapidi in stile vim |
| In più | | due riquadri, mappa dello spazio, confronto, doppioni, comandi shell |

Si cambia con l'interruttore in alto a destra, oppure con `/base` e `/avanzata`.

## L'essenziale

| | |
|---|---|
| `/` | tutti i comandi, con suggerimenti |
| `Tab` | gira il file (con due riquadri cambia lato: lì usa `Alt+Invio`) |
| `Spazio` | anteprima |
| `Ctrl+F` | filtra; `Invio` cerca nelle sottocartelle |
| `Ctrl+P` | salta a una cartella già visitata |
| `Ctrl+Z` | annulla, anche spostamenti, cestino e permessi |
| `?` | elenco completo dei tasti |

Mouse: doppio clic, tasto destro, trascinamento (Ctrl copia, una sosta apre la cartella), selezione ad area, tasto centrale per una nuova scheda, Ctrl+rotella per lo zoom. Per selezionare testo con il mouse, nella maggior parte dei terminali tieni premuto Maiusc.

Ricerca: `ext:pdf`, `tipo:immagine`, `dim:>10M`, `data:<7g`, `tag:Rosso`, `*.jpg`, `testo:parola`.

## Sicurezza dei dati

- Chi viene sostituito va nel cestino, mai perso.
- Le copie passano da un file provvisorio; spostando fra dischi, l'originale sparisce solo a copia riuscita.
- Il cestino è quello standard del desktop; etichette e note usano gli stessi attributi di Dolphin.
- Solo «Elimina per sempre» e «Svuota cestino» sono definitivi, e chiedono conferma.

## Programmi facoltativi

Se presenti, vengono usati: `fc-match` (nella finestra, per alfabeti ed emoji che il carattere incluso non ha), `ffmpeg` (miniature video, copertine, webp), `pdftoppm` (PDF), `rsvg-convert` (SVG), `7z` o `bsdtar` (7z, rar), `xz`, `zstd`, `git`, `udisksctl` (chiavette USB), `wl-copy`/`xclip`.

`verso-tui` vuole un terminale a colori pieni (kitty, Konsole, GNOME Terminal, Alacritty, foot, WezTerm…); con 256 colori funziona lo stesso. Via SSH senza colori pieni: `COLORTERM=truecolor verso-tui`.

Configurazione: `~/.config/verso/config.json`.

## Sviluppo

```bash
go test ./... && ./build.sh
```

`build.sh` rigenera i binari in `dist/`, che sono nel repository così l'installazione non richiede Go. `./build.sh release` prepara anche i pacchetti in `release/`.

Componenti di terzi: `pacchetti/LICENZE-TERZI.txt`.
