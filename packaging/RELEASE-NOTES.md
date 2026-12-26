**New: verso runs on macOS.** One app for Apple silicon and Intel, macOS 13 or later, with a native window.

Fixed:

- Opening a folder no longer cuts a dark square out of the icons below.
- The sidebar scrolls with the wheel when it does not fit, for example in a small window with music playing.
- In a narrow window the buttons of the music player no longer overlap.

**Linux**: packages for Debian/Ubuntu (`.deb`), Fedora/openSUSE (`.rpm`) and Arch (`.pkg.tar.zst`), for x86_64 and ARM64. For other distributions, the `.tar.gz` with `install.sh`.

**macOS**: open the `.dmg` and drag verso onto Applications. Videos and music need mpv: `brew install mpv ffmpeg librsvg`. verso is not signed with an Apple certificate, so if you downloaded it with the browser, the first time open *System Settings, Privacy & Security* and press **Open Anyway**.
