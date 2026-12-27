# Step 6: Desktop and packages

## In plain words

Until now, the app has been started from a terminal. This step turns it into something you download, install and double-click, on a Mac, a Windows PC or Linux.

## Goals

- On macOS and Windows, the journal has its own window instead of a browser tab. Linux keeps the browser.
- The app behaves as people expect on each system: one icon, a small menu, and it locks when the computer sleeps.
- Each system has one ordinary download.
- Anyone can check where a download came from.

## Before starting

- Step 5 is finished. Group A needs only step 2, and group D needs only step 4 and task 1 below, so both can be done earlier.
- **By hand, before task 13:** the author decides whether to pay for the Apple Developer Program (99 USD a year). The certificate shows the author's legal name. Everything else in this step works without it.
- Read "Starting, locking and quitting", "Architecture", "Tests" and "Releases" in the [spec](../docs/spec.md).
- Each task is one commit with its tests. Most of this step can only be tested on the real system, so each task names how it is checked.
- Every task logs the events the spec lists for what it builds, and adds its feature to the test from step 1 that searches the disk for readable text.

## Decisions made here

- **Early packages are test builds.** Nothing is published to strangers before step 8.
- **The window uses the system's web engine.** The local server and its checks stay as they are.
- **Closing the window locks the journal.** In a prototype, the last words typed were lost when it closed without locking first.
- **Losing a system event is harmless.** Sleep and screen lock make locking faster, but the idle time from step 2 stays the real protection.

## Tasks

### Group A: Each system's own behavior

1. **Put system features behind `desktop`.** Show the window or open a browser (moved here from step 2), show a menu, report events, show an error. One version for each system and one for tests.
   *Done when* `app` works the same with the test version, and a server that cannot start shows a native dialog on macOS and Windows and an error page on Linux.
2. **Show the journal in its own window on macOS.** The app bundle, with AppKit on the main thread and the rest of the app beside it. The usual Edit and Window menus, without which copying and pasting by keyboard do not work. Printing, saving and choosing files, and links that open in the browser. The microphone follows in step 7.
   *Done when* words typed just before closing or quitting are kept, closing warns if a change could not be saved, a second double-click shows the same window, and nothing readable is left on disk. Checked by hand.
3. **Add the menu.** Open, Lock and Quit in the menu bar or tray, with texts from the translation files.
   *Done when* all three work on macOS by hand, and the app works without the icon on a Linux desktop that shows none.
4. **Lock on system events on macOS.** Sleep, switching users, the display turning off, logout, and screen lock where it is reported.
   *Done when* each one locks the journal. Checked by hand.
5. **Lock on system events on Windows.** A hidden window for sleep, screen lock, logout and shutdown.
   *Done when* sending these messages to the window in CI locks the journal within the time Windows allows.
6. **Lock on system events on Linux.** Sleep with a short delay, screen lock and shutdown through D-Bus.
   *Done when* simulated events lock the journal in CI, and a system without them still works.
7. **Show the journal in its own window on Windows.** The same with WebView2, in a mode that keeps nothing on disk. Without WebView2, the browser opens.
   *Done when* the checks from task 2 pass on a real PC, and the Go program can still be rebuilt identically.
8. **Adjust the texts.** Several speak of tabs or "your browser". In the window, the warning about browser extensions and the explanation of the browser's spell checker do not apply.
   *Done when* no text in the window mentions a tab or the browser, except for links that open there.

### Group B: Packages

9. **Build the macOS app.** One `.dmg` for Intel and Apple silicon, for macOS 13 and later, signed only for local use.
   *Done when* it starts on both processor types, and the Go code is built for the right minimum macOS version.
10. **Build the Windows installer.** Inno Setup, one per processor type, without administrator rights, no console window.
    *Done when* CI installs, starts, unlocks, quits and uninstalls it, and the journal is still there afterwards.
11. **Build the Linux packages.** `.deb`, `.rpm` and `.tar.gz`, with a menu entry.
    *Done when* CI does the same on a clean Debian and a clean Fedora.

### Group C: Releases

12. **Build releases from a tag.** GitHub Actions, `SHA256SUMS`, attestations, immutable releases.
    *Done when* a test release can be verified with the commands in its release notes, and the Go programs for Windows and Linux can be rebuilt identically.
13. **Sign and notarize on macOS.** Only after the author has approved it. Keys are available only to release builds.
    *Done when* a downloaded copy opens on another Mac with a single confirmation.
14. **Check for new versions.** The app asks during setup and does not check until the writer agrees. It checks at most once a week, shows a link, and the choice can be changed in settings.
    *Done when* no request is made without agreement, and the request contains nothing about the writer or the journal.

### Group D: Choosing a folder

15. **Open the system's folder dialog.** For backups, restoring and exports, beside the field for the path. Where a system has no dialog, only the field is shown.
    *Done when* it works by hand on each system, and cancelling it changes nothing.

## By hand

- On macOS: the window, second launch, sleep, screen lock, logout, menu bar, and installing over an older version.
- Try the Windows installer on a real PC once, including the warning it shows.

## Not in this step

Signing on Windows, which needs an existing public release (after step 8). Homebrew, Flathub and the Microsoft Store.
