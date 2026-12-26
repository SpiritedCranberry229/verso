# verso

The file manager where every file has a back. Press **Tab** and the file turns over: behind it there is a card with its location, size, dates, permissions, tags and notes.

![verso with music playing](docs/window.png)

Videos, music, text, pictures and PDF files open inside its window. For Linux (x86_64 and ARM64) and macOS 13 or later (Apple silicon and Intel), in English and Italian.

## Install

The repository is private, so each machine needs access to GitHub first, once, with [GitHub CLI](https://cli.github.com):

```bash
gh auth login
```

Then download the right package from [Releases](https://github.com/SpiritedCranberry229/verso/releases), or from a terminal.

Debian, Ubuntu, Mint:

```bash
gh release download -R SpiritedCranberry229/verso -p "*_$(dpkg --print-architecture).deb" && sudo apt install ./verso_*.deb
```

Fedora, openSUSE (this is for `dnf`; on openSUSE use `zypper install --allow-unsigned-rpm`):

```bash
gh release download -R SpiritedCranberry229/verso -p "*.$(uname -m).rpm" && sudo dnf install ./verso-*.rpm
```

Arch:

```bash
gh release download -R SpiritedCranberry229/verso -p "*-$(uname -m).pkg.tar.zst" && sudo pacman -U verso-*.pkg.tar.zst
```

macOS, with [Homebrew](https://brew.sh) (the programs verso works with come first):

```bash
brew install mpv ffmpeg librsvg
```

```bash
gh release download -R SpiritedCranberry229/verso -p "*-macos.dmg" && open verso-*-macos.dmg
```

Then drag verso onto Applications. verso is not signed with an Apple certificate: if you downloaded it with the browser, macOS stops it the first time. Open *System Settings, Privacy & Security* and press **Open Anyway**, or run:

```bash
xattr -dr com.apple.quarantine /Applications/verso.app
```

Any Linux distribution, without `sudo` (everything goes to `~/.local`, menu entry included):

```bash
gh repo clone SpiritedCranberry229/verso && ./verso/install.sh
```

If you used this last way, update from the `verso` folder with:

```bash
git pull && ./install.sh
```

The Linux packages bring in the programs verso works with. `install.sh` cannot, so it tells you which ones are missing.

## What opens inside

| Files | Through | What you get |
|---|---|---|
| Videos | [mpv](https://mpv.io) | timeline, speed, chapters, subtitles, audio tracks, full screen, frame saving; long videos resume where you left off |
| Music | [Audacious](https://audacious-media-player.org) | a player at the bottom of the window: visualizer, timeline with the shape of the sound, covers, playlist, shuffle, repeat, equalizer |
| Text and code | [vim](https://www.vim.org) | a tab with buttons to save and close, for those who do not know vim |
| Pictures | verso | zoom, rotation, slide show |
| PDF | [Poppler](https://poppler.freedesktop.org) | pages, zoom |
| Terminal (`F4`) | your shell | a tab in the current folder |

These programs run as separate processes and keep their own licences. Without Audacious, or when it cannot reach the sound card, music plays through mpv.

On macOS, music always plays through mpv, videos are drawn by mpv’s library inside the window, and PDF files need nothing else.

To use something else, right-click a file and choose **Open with…**, once or always. *Settings, Opening files* has a choice for every kind of file.

### ArtCraft

When they are installed, [ArtCraft](https://getartcraft.com) apps open PDF files (PdfCraft), documents (WordCraft), sheets (GridCraft), slides (DeckCraft), drawings and other formats verso does not handle. Turn this off in *Settings, Opening files*, or with `/artcraft`.

## Settings

![Settings, icons page](docs/settings.png)

The gear at the top right, or `Ctrl+,`. A switch shows the advanced options.

- **Colours**: nine themes, accent colour, text size, animations.
- **Icons**: from 16 to 64 dots per side, size, palette, folder colour.
- **Any file or folder** can have its own icon and colour: right-click, **Change the icon…**

![Choosing an icon](docs/icons.png)

- **Opening files**, **Music and video**, **Text editor**: which program opens what, and how. *Easy vim* types at once and knows `Ctrl+C`, `Ctrl+V`, `Ctrl+S` and `Ctrl+Z`.
- **General**: language, what to show at the start, one click or two.

They are saved in `~/.config/verso/config.json`.

## Two modes

|  | Basic | Advanced |
|---|---|---|
| Look | large icons and buttons | list, permissions, git status, details panel |
| Letters | jump to the file that starts that way | shortcuts in the style of vim |
| Extras | | two panes, disk map, comparison, duplicates, shell commands |

Switch at the top right, or with `/basic` and `/advanced`.

## The essentials

| | |
|---|---|
| `/` | every command, with suggestions |
| `Tab` | turn the file over (with two panes it changes side: use `Alt+Enter` there) |
| `Space` | preview |
| `Ctrl+D` or the star | bookmark this folder; right-click a bookmark to move it or change its icon |
| `Ctrl+F` | filter; `Enter` searches subfolders |
| `Ctrl+P` | jump to a folder already visited |
| `Ctrl+Z` | undo, moves, trash and permissions included |
| `Ctrl` `+`, `-`, `0` | text size |
| `F4` | terminal |
| `?` | all the keys |

Mouse: double click, right click, drag (Ctrl copies, a pause opens the folder), area selection, middle button for a new tab, Ctrl+wheel to zoom. Files can be dragged from and to other applications; those inside an archive must be extracted first.

Search: `ext:pdf`, `type:image`, `size:>10M`, `date:<7d`, `tag:Red`, `*.jpg`, `text:word`. Commands and filters work in both languages.

On a Mac the shortcuts use `Cmd` in place of `Ctrl`, and `Option` copies while dragging. `Cmd+Backspace` moves to the trash, `Cmd+↑` goes to the parent folder.

On Linux it is an X11 window: on Wayland it goes through XWayland, which the main desktops already have.

## Your data is safe

- What gets replaced goes to the trash, never lost.
- Copies go through a temporary file; when moving between drives, the original disappears only once the copy has succeeded.
- The trash is the standard one of the desktop; tags and notes use the same attributes as Dolphin.
- macOS shows the trash only to trusted programs: allow verso in *System Settings, Privacy & Security, Full Disk Access* to see and restore what is in it. Moving files there works anyway.
- Only “Delete forever” and “Empty trash” are final, and they ask first.

## Optional programs

Used when present: `ffmpeg` (video thumbnails, covers, visualizer), `rsvg-convert` (SVG), `fc-match` (alphabets and emoji the built-in font lacks), `7z` or `bsdtar` (7z, rar), `xz`, `zstd`, `git`, `udisksctl` (USB sticks).

## Development

```bash
go test ./... && ./build.sh
```

`build.sh` rebuilds the binaries in `dist/`, kept in the repository so that installing does not need Go. `./build.sh release` also makes the Linux packages in `release/`; `packaging/macos/build.sh`, on a Mac, makes the disk image. To publish them, run the *Publish release* workflow from the Actions page.

Third-party components: `packaging/THIRD-PARTY-LICENSES.txt`.
