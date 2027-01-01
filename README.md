<div align="center">

<img src="docs/icon.png" width="96" alt="">

# verso

**The Linux file manager where every file has a back.**

[Website](https://spiritedcranberry229.github.io/verso/) &nbsp;&nbsp; [Download](https://github.com/SpiritedCranberry229/verso/releases/latest) &nbsp;&nbsp; [Install](#install) &nbsp;&nbsp; [What opens inside](#what-opens-inside) &nbsp;&nbsp; [Keys](#keys-and-mouse) &nbsp;&nbsp; [Build it](#build-it-yourself)

![Turning over a picture, then opening a folder](docs/flip.gif)

</div>

Select a file and press **Tab**: it turns over like a postcard. On the back are its location, size, dates, permissions, tags and your notes. Press Tab again and you see the front, with a preview of what is inside.

verso is a complete file manager for the Linux desktop, in a single program of about 9 MB, with its own pixel icons, fonts and animations. Videos, music, text, pictures and PDF files open in its window, without jumping from one application to another.

It runs on x86_64 and ARM64, whatever the distribution or desktop, in English and Italian. It is free and open source.

## Contents

- [Why verso in 2027](#why-verso-in-2027)
- [Install](#install): [Debian and Ubuntu](#debian-ubuntu-mint), [Fedora and openSUSE](#fedora-opensuse), [Arch](#arch), [any other distribution](#any-other-distribution)
- [A quick tour](#a-quick-tour)
- [What opens inside](#what-opens-inside)
- [Basic and advanced](#basic-and-advanced)
- [Make it yours](#make-it-yours)
- [Finding things](#finding-things)
- [Keys and mouse](#keys-and-mouse)
- [Your files are safe](#your-files-are-safe)
- [Questions](#questions)
- [Build it yourself](#build-it-yourself)
- [Licence](#licence)

## Why verso in 2027

File managers have looked the same for thirty years: a grid of icons, and everything interesting happens in some other window. verso starts from a different idea: a file is an object you can pick up, turn over and look into.

- **What you want to know is on the back.** No properties dialog with five tabs: one key, one card, with dates, permissions, tags, notes and checksum.
- **You stay where you are.** Listen to an album, watch a video, read a PDF, fix a text, open a terminal: all in tabs of the same window, next to your folders.
- **One file, any distribution.** The program is a single binary of about 9 MB, with fonts and icons inside. No GTK, no Qt, no Electron, no desktop to install with it.
- **It grows with you.** Large icons and buttons for those who want to click; two panes, git status, disk map, duplicates and vim-style keys for those who live on the keyboard.
- **It works with the programs Linux already does well.** mpv, vim, Audacious and Poppler do what they are best at, inside verso.
- **It forgives.** Moves, trash and permissions can be undone, and what gets replaced goes to the trash.
- **It is yours.** No account, no cloud, no telemetry. The code is open, and small enough to read.

## Install

Every file is on the [latest release](https://github.com/SpiritedCranberry229/verso/releases/latest) page. Download the one for your system, or copy the commands below.

| System | File |
|---|---|
| Debian, Ubuntu, Mint | `verso_…_amd64.deb`, or `arm64` for ARM |
| Fedora, openSUSE | `verso-….x86_64.rpm`, or `aarch64` |
| Arch, Manjaro | `verso-…-x86_64.pkg.tar.zst`, or `aarch64` |
| Other Linux distributions | `verso-…-linux-amd64.tar.gz`, or `arm64` |

### Debian, Ubuntu, Mint

```bash
curl -fLO "https://github.com/SpiritedCranberry229/verso/releases/download/v2.2.0/verso_2.2.0_$(dpkg --print-architecture).deb"
```

```bash
sudo apt install ./verso_2.2.0_*.deb
```

### Fedora, openSUSE

```bash
sudo dnf install "https://github.com/SpiritedCranberry229/verso/releases/download/v2.2.0/verso-2.2.0-1.$(uname -m).rpm"
```

On openSUSE, use `zypper install --allow-unsigned-rpm` in place of `dnf install`.

### Arch

```bash
curl -fLO "https://github.com/SpiritedCranberry229/verso/releases/download/v2.2.0/verso-2.2.0-1-$(uname -m).pkg.tar.zst"
```

```bash
sudo pacman -U verso-2.2.0-1-*.pkg.tar.zst
```

### Any other distribution

No `sudo` needed: everything goes into `~/.local`, menu entry included.

```bash
git clone --depth 1 https://github.com/SpiritedCranberry229/verso && ./verso/install.sh
```

The script tells you which of the programs verso works with are missing. The packages above install them for you.

## A quick tour

### The back of a file

![The back of a picture, with stamp, postmark, dates, note and permissions](docs/card.png)

The stamp is the file itself and the postmark is the day it last changed. Permissions are boxes you can tick. You can write a note, give the file a colour tag, copy its path or compute its checksum. Tags and notes stay with the file: Dolphin, the KDE file manager, sees them too.

### Music while you work

![Folders above, the music player below](docs/window.png)

Open a song and the player appears at the bottom of the window: visualizer, a timeline with the shape of the sound, covers, playlist, shuffle, repeat and equalizer. Keep browsing while it plays.

### Videos in a tab

![A video playing in a tab](docs/video.png)

Speed, chapters, subtitles, audio tracks, full screen, and a button that saves the current frame. Long videos resume where you left off.

### Text, with vim or without knowing it

![A Go file open in the editor](docs/text.png)

Text files open in vim, with buttons to save and close. If vim is not for you, turn on *Easy vim* in the settings: you type at once, and `Ctrl+C`, `Ctrl+V`, `Ctrl+S` and `Ctrl+Z` do what you expect.

## What opens inside

| Files | Through | What you get |
|---|---|---|
| Videos | [mpv](https://mpv.io) | timeline, speed, chapters, subtitles, frame saving |
| Music | [Audacious](https://audacious-media-player.org), or mpv | the player at the bottom of the window |
| Text and code | [vim](https://www.vim.org) | a tab with buttons to save and close |
| Pictures | verso | zoom, rotation, slide show |
| PDF | [Poppler](https://poppler.freedesktop.org) | pages, zoom |
| Archives | verso, `7z`, `bsdtar` | browse them like folders, extract, create |
| Terminal (`F4`) | your shell | a tab in the current folder |

These programs are separate and keep their own licences. verso also uses, when present: `ffmpeg` for video thumbnails, covers and the visualizer, `rsvg-convert` for SVG, `xz`, `zstd`, `git`, `fc-match` for alphabets and emoji missing from the built-in font and `udisksctl` for USB sticks.

To open something elsewhere, right-click it and choose **Open with…**, once or always.

**ArtCraft.** When they are installed, [ArtCraft](https://getartcraft.com) apps open PDF files (PdfCraft), documents (WordCraft), sheets (GridCraft), slides (DeckCraft), drawings and other formats verso does not handle. Turn this off in *Settings, Opening files*, or with `/artcraft`.

## Basic and advanced

![Advanced mode: list, details panel and tags](docs/advanced.png)

One program, two characters. Switch at the top right, or with `/basic` and `/advanced`.

|  | Basic | Advanced |
|---|---|---|
| Look | large icons and buttons | list, permissions, git status, details panel |
| Letters | jump to the file that starts that way | shortcuts in the style of vim |
| Extras | | two panes, disk map, folder comparison, duplicates, shell commands |

## Make it yours

![The light theme](docs/light.png)

The gear at the top right, or `Ctrl+,`, opens the settings. A switch shows the advanced ones.

- **Lights**: next to each drive, green when it reads and red when it writes, straight from the kernel's counters
- **Colours**: nine themes (Ink, Paper, Breeze, Nord, Gruvbox, Catppuccin, Dracula, Tokyo Night, Phosphor), twenty-nine extra ones from the Catode desktop, or the theme chosen in Regia, followed while verso is open; accent colour, text size, and how many animations you want, from none to all.
- **Icons**: from 16 to 64 dots per side, four sizes, palettes, folder colour.
- **Opening files**, **Music and video**, **Text editor**: which program opens what, and how.
- **General**: language, what to show at the start, one click or two.

![Settings, icons page](docs/settings.png)

Any file or folder can have an icon and a colour of its own: right-click, **Change the icon…**

![Choosing an icon for a folder](docs/icons.png)

Settings are saved in `~/.config/verso/config.json`.

## Finding things

`Ctrl+F` filters the current folder as you type; `Enter` searches the subfolders too. Words and filters mix freely, in English or Italian.

| Write | To find |
|---|---|
| `*.jpg` or `ext:pdf` | an extension |
| `type:image` | a kind of file |
| `size:>10M` | files larger than 10 MB |
| `date:<7d` | files changed in the last week |
| `tag:Red` | a tag |
| `text:word` | files that contain a word |

`Ctrl+P` jumps to a folder you have already visited: a few letters are enough.

## Keys and mouse

You do not need to remember any of these: press `/` and every command appears, with suggestions.

| Key | |
|---|---|
| `Tab` | turn the file over (with two panes it changes side: use `Alt+Enter` there) |
| `Space` | preview |
| `Ctrl+Z` | undo: moves, trash and permissions included |
| `Ctrl+D` or the star | bookmark this folder |
| `Ctrl` with `+`, `-`, `0` | text size |
| `F4` | terminal |
| `?` | all the keys |

| Mouse | |
|---|---|
| Drag | move; with Ctrl, copy; pause on a folder to open it |
| Drag on an empty area | select |
| Middle button | open in a new tab |
| Ctrl and wheel | icon size |

Files can be dragged from and to other applications. Those inside an archive must be extracted first.

## Your files are safe

- What gets replaced goes to the trash.
- Copies go through a temporary file. When moving between drives, the original disappears only once the copy has succeeded.
- The trash is the one your desktop already uses.
- Only **Delete forever** and **Empty trash** are final, and they ask first.

## Questions

**Does it work on Wayland?** Yes, through XWayland, which the main desktops already have.

**A video or a song does not play.** Check that mpv is installed. Music plays through mpv when Audacious is missing or cannot reach the sound card.

**How do I update?** Install the new package over the old one: your settings stay. If you used `install.sh`, run this in the `verso` folder:

```bash
git pull && ./install.sh
```

**How do I start it from a terminal?** `verso`, or `verso ~/Pictures` to open a folder.

## Build it yourself

You need [Go](https://go.dev) at the version in `go.mod`, and no C compiler.

```bash
go test ./... && ./build.sh
```

`build.sh` puts the programs in `dist/`. `./build.sh release` also makes the packages, in `release/`. The *Publish release* workflow, on the Actions page, does all of this and publishes the result.

verso draws every pixel of its window: a grid of cells becomes an image, which goes to the screen through X11.

| Where | What |
|---|---|
| `app.go`, `input.go`, `commands.go` | the program: state, keys, commands |
| `draw.go`, `canvas.go`, `raster.go` | from the interface to the pixels |
| `pixel.go`, `icons.go` | the icons |
| `fsmodel.go`, `ops.go`, `archive.go` | files, copies, archives |
| `video.go`, `music.go`, `terminal.go`, `viewer.go` | what opens inside |
| `window_linux.go`, `dnd_linux.go`, `sys_linux.go` | window, drag and drop, desktop |
| `lang_it.go` | the Italian translation |

## Licence

Idea and project by **[SpiritedCranberry229](https://github.com/SpiritedCranberry229)**.

You can use, change and redistribute verso, also in other projects, under the [Apache License 2.0](LICENSE). If you distribute a copy or a version of your own, you must:

- keep the attribution written in [`NOTICE`](NOTICE), with the name of the author;
- include the licence;
- say which files you changed.

Fonts and libraries used, with their licences: [`packaging/THIRD-PARTY-LICENSES.txt`](packaging/THIRD-PARTY-LICENSES.txt).
