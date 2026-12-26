# verso

Il gestore di file da terminale in cui ogni file ha un retro. Premi **Tab** e il file si gira: dietro c'è una cartolina con posizione, dimensione, date, permessi, etichette e note.

Un solo programma, nessuna dipendenza. Solo Linux.

## Installazione

Il repository è privato, quindi serve prima l'accesso a GitHub (una volta sola per macchina, con [GitHub CLI](https://cli.github.com)):

```bash
gh auth login
```

```bash
gh repo clone SpiritedCranberry229/verso && ./verso/install.sh
```

Per aggiornare, dalla cartella `verso`:

```bash
git pull && ./install.sh
```

Copia `verso` in `~/.local/bin` (il binario pronto in `dist/`, oppure lo compila se hai Go). Per restare, all'uscita, nella cartella in cui eri arrivato, aggiungi al tuo `~/.bashrc` o `~/.zshrc`:

```bash
eval "$(verso --init bash)"
```

e avvialo con `v`. Con fish: `verso --init fish | source`.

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

Se presenti, vengono usati: `ffmpeg` (miniature video, copertine, webp), `pdftoppm` (PDF), `rsvg-convert` (SVG), `7z` o `bsdtar` (7z, rar), `xz`, `zstd`, `git`, `udisksctl` (chiavette USB), `wl-copy`/`xclip`.

Serve un terminale a colori pieni (kitty, Konsole, GNOME Terminal, Alacritty, foot, WezTerm…); con 256 colori funziona lo stesso. Via SSH senza colori pieni: `COLORTERM=truecolor verso`.

Configurazione: `~/.config/verso/config.json`.

## Sviluppo

```bash
go test ./... && ./build.sh
```

`build.sh` rigenera i binari in `dist/`, che sono nel repository così l'installazione non richiede Go.
