<div align="center">

<img src="docs/icon.png" width="96" alt="">

# verso

**The file manager where every file has a back.**

[Download](https://github.com/SpiritedCranberry229/verso/releases/latest) &nbsp;&nbsp; [Install](#install) &nbsp;&nbsp; [What opens inside](#what-opens-inside) &nbsp;&nbsp; [Keys](#keys-and-mouse) &nbsp;&nbsp; [Build it](#build-it-yourself)

![Turning over a picture, then opening a folder](docs/flip.gif)

</div>

Select a file and press **Tab**: it turns over like a postcard. On the back are its location, size, dates, permissions, tags and your notes. Press Tab again and you see the front, with a preview of what is inside.

verso is a complete file manager in a single program of about 9 MB, with its own pixel icons, fonts and animations. Videos, music, text, pictures and PDF files open in its window, without jumping from one application to another.

It runs on **Linux** (x86_64 and ARM64) and **macOS 13 or later** (Apple silicon and Intel), in English and Italian.

## Contents

- [Install](#install): [Debian and Ubuntu](#debian-ubuntu-mint), [Fedora and openSUSE](#fedora-opensuse), [Arch](#arch), [macOS](#macos), [any Linux](#any-linux-without-sudo)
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

## Install

Every file is on the [latest release](https://github.com/SpiritedCranberry229/verso/releases/latest) page. Download the one for your system, or copy the commands below.

The repository is private: from the browser, sign in to GitHub first. The commands need [GitHub CLI](https://cli.github.com), signed in once on each machine:

```bash
gh auth login
```

| System | File |
|---|---|
| Debian, Ubuntu, Mint | `verso_…_amd64.deb`, or `arm64` for ARM |
| Fedora, openSUSE | `verso-….x86_64.rpm`, or `aarch64` |
| Arch, Manjaro | `verso-…-x86_64.pkg.tar.zst`, or `aarch64` |
| Other Linux distributions | `verso-…-linux-amd64.tar.gz`, or `arm64` |
| macOS | `verso-…-macos.dmg`, the same for every Mac |

### Debian, Ubuntu, Mint

```bash
gh release download v2.1.0 -R SpiritedCranberry229/verso -p "*_$(dpkg --print-architecture).deb"
```

```bash
sudo apt install ./verso_2.1.0_*.deb
```

### Fedora, openSUSE

```bash
gh release download v2.1.0 -R SpiritedCranberry229/verso -p "*.$(uname -m).rpm"
```

```bash
sudo dnf install ./verso-2.1.0-1.*.rpm
```

On openSUSE, use `zypper install --allow-unsigned-rpm` in place of `dnf install`.

### Arch

```bash
gh release download v2.1.0 -R SpiritedCranberry229/verso -p "*-$(uname -m).pkg.tar.zst"
```

```bash
sudo pacman -U verso-2.1.0-1-*.pkg.tar.zst
```

### macOS

1. Download the `.dmg`, open it and drag verso onto Applications.
2. Install the programs that play videos and music, with [Homebrew](https://brew.sh):

   ```bash
   brew install mpv ffmpeg librsvg
   ```

3. Open verso. It is not signed with an Apple certificate, so macOS stops it the first time: go to *System Settings, Privacy & Security* and press **Open Anyway**.

### Any Linux, without sudo

Everything goes into `~/.local`, menu entry included.

```bash
gh repo clone SpiritedCranberry229/verso && ./verso/install.sh
```

The script tells you which of the programs verso works with are missing. The packages above install them for you.

## A quick tour

### The back of a file

![The back of a picture, with stamp, postmark, dates, note and permissions](docs/card.png)

The stamp is the file itself and the postmark is the day it last changed. Permissions are boxes you can tick. You can write a note, give the file a colour tag, copy its path or compute its checksum. Tags and notes stay with the file: on Linux, Dolphin sees them too.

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

| Files | Linux | macOS | What you get |
|---|---|---|---|
| Videos | [mpv](https://mpv.io) | mpv | timeline, speed, chapters, subtitles, frame saving |
| Music | [Audacious](https://audacious-media-player.org), or mpv | mpv | the player at the bottom of the window |
| Text and code | [vim](https://www.vim.org) | vim | a tab with buttons to save and close |
| Pictures | verso | verso | zoom, rotation, slide show |
| PDF | [Poppler](https://poppler.freedesktop.org) | macOS itself | pages, zoom |
| Archives | verso, `7z`, `bsdtar` | the same | browse them like folders, extract, create |
| Terminal (`F4`) | your shell | your shell | a tab in the current folder |

These programs are separate and keep their own licences. verso also uses, when present: `ffmpeg` for video thumbnails, covers and the visualizer, `rsvg-convert` for SVG, `xz`, `zstd`, `git`, and on Linux `fc-match` for alphabets and emoji missing from the built-in font and `udisksctl` for USB sticks.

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

- **Colours**: nine themes (Ink, Paper, Breeze, Nord, Gruvbox, Catppuccin, Dracula, Tokyo Night, Phosphor), accent colour, text size, and how many animations you want, from none to all.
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

**On a Mac**, shortcuts use `Cmd` in place of `Ctrl`, and `Option` copies while dragging. `Cmd+Backspace` moves to the trash, `Cmd+↑` goes to the parent folder.

## Your files are safe

- What gets replaced goes to the trash.
- Copies go through a temporary file. When moving between drives, the original disappears only once the copy has succeeded.
- The trash is the one your desktop already uses.
- Only **Delete forever** and **Empty trash** are final, and they ask first.

## Questions

**Does it work on Wayland?** Yes, through XWayland, which the main desktops already have.

**Why is the trash empty on macOS?** macOS shows it only to programs you trust. Allow verso in *System Settings, Privacy & Security, Full Disk Access*. Moving files to the trash works anyway.

**A video or a song does not play.** Check that mpv is installed. On Linux, music plays through mpv when Audacious is missing or cannot reach the sound card.

**How do I update?** Install the new package over the old one: your settings stay. If you used `install.sh`, run this in the `verso` folder:

```bash
git pull && ./install.sh
```

**How do I start it from a terminal?** `verso`, or `verso ~/Pictures` to open a folder. This is for Linux; on a Mac use `open -a verso ~/Pictures`.

## Build it yourself

You need [Go](https://go.dev) at the version in `go.mod`, and no C compiler.

```bash
go test ./... && ./build.sh
```

`build.sh` puts the Linux programs in `dist/`. `./build.sh release` also makes the packages, in `release/`. On a Mac, `packaging/macos/build.sh` makes the disk image. The *Publish release* workflow, on the Actions page, does all of this and publishes the result.

verso draws every pixel of its window: a grid of cells becomes an image, which goes to X11 on Linux and to Cocoa on macOS.

| Where | What |
|---|---|
| `app.go`, `input.go`, `commands.go` | the program: state, keys, commands |
| `draw.go`, `canvas.go`, `raster.go` | from the interface to the pixels |
| `pixel.go`, `icons.go` | the icons |
| `fsmodel.go`, `ops.go`, `archive.go` | files, copies, archives |
| `video.go`, `music.go`, `terminal.go`, `viewer.go` | what opens inside |
| `*_linux.go`, `*_darwin.go` | what differs between the two systems |
| `lang_it.go` | the Italian translation |

## Licence

Idea and project by **[SpiritedCranberry229](https://github.com/SpiritedCranberry229)**.

You can use, change and redistribute verso, also in other projects, under the [Apache License 2.0](LICENSE). If you distribute a copy or a version of your own, you must:

- keep the attribution written in [`NOTICE`](NOTICE), with the name of the author;
- include the licence;
- say which files you changed.

Fonts and libraries used, with their licences: [`packaging/THIRD-PARTY-LICENSES.txt`](packaging/THIRD-PARTY-LICENSES.txt).
