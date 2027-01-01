The file manager where every file has a back: press **Tab** and it turns over.

New in 2.2:

- **Drive lights**: next to each drive, green when it reads and red when it writes. They can be turned off in the settings.
- **Tasks redrawn**: the sheets that fly from one folder to the other are real pixel-art files now, each with the icon of its kind.
- **29 extra themes** in Settings, Colours, and "Like the system", which follows the theme of the Regia desktop while verso is open. The nine themes of before are still there.
- `verso --set-theme NAME` changes the theme from a script, also in the windows already open.

Fixed:

- Opening the trash no longer waits for drives that are asleep, or for network drives that do not answer: it opens at once and adds the rest when it arrives.
- Emptying the trash no longer holds up the window.

**Which file**: `.deb` for Debian, Ubuntu and Mint; `.rpm` for Fedora and openSUSE; `.pkg.tar.zst` for Arch; `.tar.gz` with `install.sh` for any other distribution. Each for x86_64 (`amd64`) and ARM64. The [README](https://github.com/SpiritedCranberry229/verso#install) has the commands.
