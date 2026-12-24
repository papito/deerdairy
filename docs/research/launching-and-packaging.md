# Launching and packaging a windowless Go app

Research for [#8](https://github.com/papito/deerdairy/issues/8). It feeds [#23](https://github.com/papito/deerdairy/issues/23) (start, unlock, lock, quit) and [#26](https://github.com/papito/deerdairy/issues/26) (packaging, signing, release).

All pages, prices and versions were read on 2026-12-24. "Tested" means a small throwaway Go program, run on macOS 27.2.1 (Apple silicon) with Go 1.27.5. Nothing was tested on Windows or Linux. Third-party libraries were read, not run.

## Short answer

- **Starting without a terminal is easy.** Use a `.app` bundle on macOS, the `windowsgui` linker flag on Windows, and a `.desktop` file on Linux.
- **A second double-click behaves differently on macOS.** Windows and Linux start a second process. macOS sends an event to the running app instead, and a plain Go program never sees it. The macOS build therefore needs a small AppKit event loop, even without a menu bar icon.
- **A tray icon needs C only on macOS.** That costs little, because Apple's signing tools already call for a macOS build machine, and GitHub provides those free to public repositories.
- **A tray icon can't be the only way to quit.** Windows hides new icons in an overflow menu, and GNOME doesn't show them at all. The browser UI needs its own Lock and Quit buttons.
- **Strangers can open an unsigned build on macOS and most Windows PCs, but only by overriding a security warning.** Windows PCs with Smart App Control may block it, with no way to allow a single app.
- **Signing on macOS costs 99 USD a year.** There is no waiver for individuals. On Windows, signing is free for projects that qualify, and otherwise starts at 49 EUR. New apps still show a warning until they build a reputation.
- **Sleep, screen lock and shutdown events are hints, not guarantees.** They allow between zero and 30 seconds, and macOS has no documented screen lock event. An idle timer should do the main work of locking the Journal, and unsaved text should be saved, encrypted, as the user types.

## Recommendations

### For #23: start, unlock, lock and quit

1. Let one process own the Journal by holding an operating system file lock. The lock disappears if the process crashes, so there is no stale lock to clean up.
2. On a second launch, ask the running instance to open a browser tab, then exit. On macOS, also handle the "reopen" event.
3. Put Lock and Quit in the browser UI on every platform. Add a tray icon as a convenience, using `fyne.io/systray`.
4. Lock the Journal after a period of inactivity, measured by the wall clock. Also lock on sleep, screen lock and logout where the system reports them.
5. Never leave saving until shutdown.

### For #26: packaging, signing and release

1. **macOS:** ship a signed, notarized `.dmg` containing a universal `.app`. Pay the 99 USD if strangers are expected to install v1. Nothing cheaper removes the warning.
2. **Windows:** ship one per-user installer. Apply to SignPath Foundation (free) once a first release exists. If it says no, use Azure Artifact Signing or Certum.
3. **Linux:** ship `.deb` and `.rpm` packages plus a `.tar.gz`. Leave Flathub until after v1.
4. **All platforms:** build on GitHub Actions from a tag, and publish checksums, build attestations and an immutable release. All of this is free for a public repository.

### Alternatives

- **No tray icon in v1.** This removes a dependency, but macOS still needs an event loop for second launches and Quit.
- **A tray library with no C at all.** [`gogpu/systray`](https://github.com/gogpu/systray/tree/366322c3583be92d099d44b4ff43fbdab7f663d1) is the newest option. It is less than a year old and still changes its API, so look again after v1.
- **Microsoft Store.** An MSIX package in the Store is signed for free and shows no warnings. Read the [data loss risk](#where-app-data-lives) first.

## What signing costs

| Option | Price | Who can use it | Name users see | Effect |
|---|---|---|---|---|
| [Apple Developer Program](https://developer.apple.com/programs/whats-included/) | 99 USD a year | Anyone of legal age. [Fee waivers](https://developer.apple.com/help/account/membership/fee-waivers/) are only for nonprofits, accredited schools and government bodies | The developer's, enrolled under their [legal name](https://developer.apple.com/programs/enroll/) | One simple confirmation on first open |
| [SignPath Foundation](https://signpath.org/terms.html) | Free | Open-source projects it accepts | SignPath Foundation | Windows reputation builds over time |
| [Certum Open Source, cloud](https://shop.certum.eu/open-source-code-signing-on-simplysign.html) | 49 EUR before tax | Individuals with a public open-source project | "Open Source Developer" and the person's name | Same |
| [Azure Artifact Signing](https://learn.microsoft.com/en-us/windows/apps/package-and-deploy/code-signing-options) | [9.99 USD a month](https://prices.azure.com/api/retail/prices?$filter=contains(productName,'Trusted%20Signing')) | Individuals in the US and Canada; organizations in [more countries](https://learn.microsoft.com/en-us/azure/artifact-signing/quickstart) | The person or organization | Same |
| [SSL.com individual certificate](https://www.ssl.com/products/software-integrity/code-signing/iv/) | 129 USD a year, plus key storage: a 379 USD token or [cloud signing from 20 USD a month](https://www.ssl.com/guide/esigner-pricing-for-code-signing/) | Individuals | The person's name | Same |
| [Microsoft Store, MSIX](https://learn.microsoft.com/en-us/windows/apps/package-and-deploy/code-signing-options) | Free, [including registration](https://learn.microsoft.com/en-us/windows/apps/publish/partner-center/open-a-developer-account) | Individuals and companies | Store listing | No warnings |

Notes on the Windows options:

- **SignPath** requires an OSI-approved license with no commercial dual licensing, no proprietary parts, and a project that is [already released in the form to be signed](https://signpath.org/terms.html). It also wants "a certain verifiable reputation" and approves every release by hand. The first release therefore can't be signed this way. A bundled speech model with a restrictive license could rule the project out, which matters for [#18](https://github.com/papito/deerdairy/issues/18).
- **Certum** [verifies identity](https://support.certum.eu/en/code-signing-required-documents/) and issues this certificate only to individuals. Signing uses [codes from a phone app](https://shop.certum.eu/open-source-code-signing-on-simplysign.html), so unattended signing in CI is unverified. The page doesn't state how long the certificate lasts. Industry rules cap it at [460 days](https://cabforum.org/working-groups/code-signing/requirements/).
- **Azure** needs a billing account in the individual's legal name, and the [certificate shows their city, state and country](https://learn.microsoft.com/en-us/azure/artifact-signing/quickstart).
- **Extended Validation (EV) certificates** cost 400 USD a year or more and [no longer avoid the warning](https://learn.microsoft.com/en-us/windows/apps/package-and-deploy/smartscreen-reputation).

Most of these options publish the author's legal name. That is a personal decision, not only a price comparison.

## Evidence

### Hiding the terminal, and what to ship

**macOS.** A program inside a `.app` bundle starts without Terminal. Setting [`LSUIElement`](https://developer.apple.com/documentation/bundleresources/information-property-list/lsuielement) in its `Info.plist` also keeps it out of the Dock.

- Apple's notary service [accepts disk images, installer packages and ZIP files](https://developer.apple.com/documentation/security/customizing-the-notarization-workflow). A disk image is the best fit, because the notarization ticket can be attached to it. A ZIP file can't carry one.
- Ship one app for both Intel and Apple silicon. Apple will keep general support for running Intel apps on Apple silicon [only through macOS 27](https://developer.apple.com/documentation/apple-silicon/about-the-rosetta-translation-environment).
- Go 1.27 [requires macOS 13 or later](https://go.dev/doc/go1.27#darwin).
- When C code is used, set the minimum macOS version explicitly. Tested: a build with C targeted macOS 27.2, the version of the build machine, while a pure Go build targeted 13.0. Adding `-mmacosx-version-min=13.0` to `CGO_CFLAGS` and `CGO_LDFLAGS` fixed it.

**Windows.** Build with [`-ldflags=-H=windowsgui`](https://pkg.go.dev/cmd/link@go1.27.5), which writes a "GUI binary" instead of a "console binary".

- A per-user installer can use [`%LOCALAPPDATA%\Programs`](https://learn.microsoft.com/en-us/windows/win32/shell/knownfolderid), which needs no administrator rights.
- [Inno Setup](https://jrsoftware.org/inno-setup) supports this kind of installation and asks only commercial users to buy a license. [NSIS](https://nsis.sourceforge.io/Main_Page) is an open-source alternative. [WiX v7](https://docs.firegiant.com/wix/osmf/) charges a fee only for revenue-generating use above 10,000 USD a year.
- Prefer one file over an installer plus a portable version. Windows tracks reputation [per file and per publisher](https://learn.microsoft.com/en-us/windows/apps/package-and-deploy/smartscreen-reputation), so extra files split the download count.

**Linux.** A [`.desktop` file](https://specifications.freedesktop.org/desktop-entry/latest-single/) adds the app to the menu, and `Terminal=false` keeps the terminal away.

| Format | For | Against |
|---|---|---|
| `.deb` and `.rpm` | Installs a menu entry. Go's [nfpm](https://github.com/goreleaser/nfpm) builds both | Covers only those distribution families |
| AppImage | One file for most distributions | The user must first [mark it as executable](https://docs.appimage.org/introduction/quickstart.html) |
| `.tar.gz` | Simplest, and keeps the executable permission | No menu entry without an install step |
| Flathub | App store experience and updates | See below |

[Flathub's rules](https://docs.flathub.org/docs/for-app-authors/requirements) reject tray-only apps and apps with a short history. They also require disclosure of any AI-generated material in the app, and forbid it in the Flathub manifest. Whether Flathub would accept an app whose only window is a browser tab is unverified.

### Opening the default browser

| System | Method |
|---|---|
| macOS | The `open` command, or [`NSWorkspace.open`](https://developer.apple.com/documentation/appkit/nsworkspace/open(_:)) |
| Windows | [`ShellExecuteW`](https://learn.microsoft.com/en-us/windows/win32/api/shellapi/nf-shellapi-shellexecutew) |
| Linux | [`xdg-open`](https://wiki.freedesktop.org/Software/xdg-utils/), or the [OpenURI portal](https://flatpak.github.io/xdg-desktop-portal/docs/doc-org.freedesktop.portal.OpenURI.html) inside a sandbox |

[`cli/browser`](https://github.com/cli/browser/tree/1dd80dd27d1a55cc7aadace58781405509bf53a2) v1.3.0 wraps the first method on each system without C. It is small enough to copy instead of importing.

`open` and `xdg-open` receive the address as a command-line argument, which other programs may be able to read. If the address carries a login token, the token should work once and expire quickly. This is a point for [#22](https://github.com/papito/deerdairy/issues/22).

### Second launch

**Finding the running instance.** Microsoft warns that another program can create a named mutex first and block the app. It recommends [a locked file in the user's profile](https://learn.microsoft.com/en-us/windows/win32/api/synchapi/nf-synchapi-createmutexw) for one instance per user. The operating system releases file locks when the process ends, on [Windows](https://learn.microsoft.com/en-us/windows/win32/api/fileapi/nf-fileapi-lockfileex) and on [Linux](https://man7.org/linux/man-pages/man2/flock.2.html). [`gofrs/flock`](https://github.com/gofrs/flock) v0.13.2 covers all three systems.

**Handing over.** One workable design:

1. The first instance takes the lock, then writes its address and a control token to a file only the user can read.
2. The second instance fails to get the lock, reads that file, and asks the first to open a tab.
3. The second instance exits.

The file must never contain the Passphrase or any key.

**macOS.** By default the system [opens the app that is already running](https://developer.apple.com/documentation/appkit/nsworkspace/openconfiguration/createsnewapplicationinstance) instead of starting another. The running app receives a [reopen event](https://developer.apple.com/documentation/appkit/nsapplicationdelegate/applicationshouldhandlereopen(_:hasvisiblewindows:)). Tested:

| App | Second launch | Quit request |
|---|---|---|
| Plain Go program in a `.app` | Nothing happens, and no error appears | No response |
| Go program with an AppKit event loop and an app delegate | Reopen event received | Received |

`fyne.io/systray` doesn't handle the reopen event. Its `Run` function [installs its own app delegate](https://github.com/fyne-io/systray/blob/fd428cd3214656deb9ecfd5691a8324ae669156d/systray_darwin.m#L355-L363), but `RunWithExternalLoop` leaves that role to the app, so Deer Dairy can supply its own. A second route also worked in the test: registering an Apple event handler once the event loop is running. Registering it before the loop started had no effect.

The file lock is still needed on macOS, because `open -n` or a second copy of the app can start another process.

### Menu bar and tray icons

| Library | C needed | State |
|---|---|---|
| [`fyne.io/systray`](https://github.com/fyne-io/systray/tree/fd428cd3214656deb9ecfd5691a8324ae669156d) v1.12.2, Apache-2.0 | macOS only | Active, maintained by the Fyne team |
| [`energye/systray`](https://github.com/energye/systray/tree/9f1f24dd7ef51d4ee522a5fabb63c8b814442b81), Apache-2.0 | macOS only | Last commit January 2026 |
| [`getlantern/systray`](https://github.com/getlantern/systray/tree/22c167e80905f87867fc05fbe553342578976d7b), Apache-2.0 | macOS and Linux | Last commit November 2023 |
| [`gogpu/systray`](https://github.com/gogpu/systray/tree/366322c3583be92d099d44b4ff43fbdab7f663d1) v0.4.3, MIT | None | Created April 2026, one main author, breaking changes this month |

The Fyne README says the package needs C, but in v1.12.2 only the macOS file uses it. Apache-2.0 code [can be used in GPL-3 projects](https://www.apache.org/licenses/GPL-compatibility.html).

**Cross-compiling.** Go [turns C support off by default when cross-compiling](https://pkg.go.dev/cmd/cgo@go1.27.5), and using it needs a C cross-compiler. Windows and Linux builds need no C, so any machine can produce them. macOS builds with C should run on a Mac. If voice-to-text ([#18](https://github.com/papito/deerdairy/issues/18)) brings in a C library, this advantage is lost on every platform.

**Visibility.**

- Windows puts new icons in the [overflow area](https://learn.microsoft.com/en-us/windows/win32/shell/notification-area), and only the user can move them out.
- GNOME [stopped showing status icons by default in version 3.26](https://blogs.gnome.org/aday/2017/08/31/status-icons-and-gnome/). Users need [an extension](https://extensions.gnome.org/extension/615/appindicator-support/).
- GNOME's list of background apps [covered only Flatpak apps](https://release.gnome.org/44/) when it was introduced. Whether that has changed is unverified.

### What users see when they open an unsigned download

**macOS 27.** These steps come from Apple's [support article](https://support.apple.com/en-us/102445) and [Mac User Guide](https://support.apple.com/guide/mac-help/open-a-mac-app-from-an-unknown-developer-mh40616/mac):

1. The user double-clicks the app. An alert says Apple can't check it for malicious software. The buttons are Move to Trash and Done.
2. The user opens System Settings > Privacy & Security and scrolls down to Security.
3. They click Open Anyway. The button stays available for about an hour after the failed attempt.
4. The warning appears again, and they confirm.
5. They enter their login password. After that, the app opens normally.

The old Control-click shortcut [stopped working in macOS 15](https://developer.apple.com/news/?id=saqachfa).

There is a trap here. Apple silicon Macs [run only signed programs](https://developer.apple.com/documentation/macos-release-notes/macos-big-sur-11_0_1-universal-apps-release-notes), so Go adds a [minimal, anonymous signature](https://github.com/golang/go/blob/f5502b774a978526436e7e00b1ddcdd37467d183/src/cmd/internal/codesign/codesign.go#L5-L10) to the executable. Tested: placing that executable in a `.app` makes the bundle's signature invalid. macOS treats [such bundles as damaged](https://goreleaser.com/customization/sign/notarize/). Even an unsigned release must therefore run `codesign --force -s -` on the finished bundle. Tested: that makes the signature valid, but Gatekeeper still rejects the app, so the steps above still apply.

A signed and notarized app shows only [one question on first open](https://support.apple.com/en-us/102445).

**Windows.**

1. Microsoft Edge [may warn about the download](https://support.microsoft.com/en-us/edge/how-can-smartscreen-help-protect-me-in-microsoft-edge) if the file is not well known.
2. On opening it, the user sees ["Windows protected your PC"](https://learn.microsoft.com/en-us/windows/apps/package-and-deploy/smartscreen-reputation).
3. They click [More info, then Run anyway](https://learn.microsoft.com/en-us/windows/apps/package-and-deploy/publish-first-app). Company policy can remove that choice.

If Smart App Control is on, an app that Microsoft's service doesn't recognize is [blocked unless it has a valid signature](https://support.microsoft.com/en-us/windows/security/threat-malware-protection/smart-app-control-frequently-asked-questions). The user can't allow one app, only turn the whole feature off. This is the strongest reason to sign on Windows.

Signing doesn't remove the first warning. It shows the publisher's name, and lets trust [carry over to later versions](https://learn.microsoft.com/en-us/windows/apps/package-and-deploy/smartscreen-reputation). Microsoft says building a reputation can take several weeks and hundreds of installs. An unsigned app starts from zero with every release.

**Linux.** No system-wide signature check for a single downloaded program turned up in the sources read. The obstacle is the executable permission. GNOME Files [launches a program only if that permission is set](https://gitlab.gnome.org/GNOME/nautilus/-/blob/46ddf262b21c963629d6f38396cac26a512cd4bd/src/nautilus-file.c#L6743-6759), and an AppImage needs it [set by hand](https://docs.appimage.org/introduction/quickstart.html) after download. KDE was not checked.

### Signing and notarizing in CI

**macOS.** [Apple requires](https://developer.apple.com/documentation/security/notarizing-macos-software-before-distribution) a Developer ID certificate, valid signatures on every executable, the hardened runtime and a secure timestamp. The steps are:

1. Sign the app with `codesign`.
2. Build and sign the disk image.
3. Submit it with [`xcrun notarytool submit --wait`](https://developer.apple.com/documentation/security/customizing-the-notarization-workflow). Most submissions finish within 5 minutes, and 98 percent within 15.
4. Attach the ticket with `xcrun stapler staple`, so the first open works offline.

Existing releases [keep working after the certificate or membership expires](https://developer.apple.com/help/account/certificates/create-developer-id-certificates/), but not if the certificate is revoked. Any helper program or library shipped for voice-to-text must be signed too.

| Tool | Runs on | Fit |
|---|---|---|
| Apple's own tools | macOS | Best fit. A short script is enough |
| [GoReleaser](https://goreleaser.com/customization/sign/notarize/) | Any | The free version notarizes bare executables only. App bundles, disk images and their notarization need [Pro, from 165 USD a year](https://goreleaser.com/pro/) |
| [quill](https://github.com/anchore/quill/tree/9cdb0823ea1d2c45dcc11557f8c5cd7291c75d29) v0.7.1 | Any | Bare executables. GoReleaser's free version uses it |
| [apple-codesign](https://github.com/indygreg/apple-platform-rs) 0.29.0 | Any | Last release November 2024. Not examined further |

**Windows.** Microsoft's [signing action](https://github.com/Azure/artifact-signing-action/tree/060bd64444f20b44a416ec642dfcc1e6a862fae3) runs only on Windows machines. [Jsign](https://ebourg.github.io/jsign/) 7.7 runs anywhere and supports Azure, Certum's cloud, SignPath and SSL.com. Certificate keys [must be kept in secure hardware](https://cabforum.org/working-groups/code-signing/requirements/), so a key file stored as a CI secret is no longer an option.

**Package managers.** Homebrew [requires casks to pass Gatekeeper](https://docs.brew.sh/Acceptable-Casks), so an unsigned app can't be listed there.

### Proving where a download came from

**Reproducible builds.** For Go programs without C, [`CGO_ENABLED=0 go build -trimpath`](https://go.dev/blog/rebuild) is enough, given the same Go version. That covers Windows and Linux. Builds with C also depend on the C compiler, so macOS builds can be repeated only with the same Apple tools. Tested: two builds of a small program in different folders matched exactly, both with and without C, on one machine.

Signing changes the file, so a signed release never matches a rebuild byte for byte. Go's own project handles this by [comparing files after removing the signatures](https://go.dev/blog/rebuild).

**Checksums and attestations.**

- [GitHub artifact attestations](https://docs.github.com/en/actions/concepts/security/artifact-attestations) record which commit and workflow built a file. They are free for public repositories. Users check them with [`gh attestation verify`](https://docs.github.com/en/actions/how-tos/secure-your-work/use-artifact-attestations/use-artifact-attestations).
- [Immutable releases](https://docs.github.com/en/code-security/concepts/supply-chain-security/immutable-releases) stop files and tags from changing after publication, and add their own attestation. Users check a file with [`gh release verify-asset`](https://docs.github.com/en/code-security/how-tos/secure-your-supply-chain/secure-your-dependencies/verify-release-integrity).
- A `SHA256SUMS` file helps people without the GitHub CLI. On its own, it proves only that the download is intact. [Cosign](https://docs.sigstore.dev/cosign/signing/signing_with_blobs/) or [minisign](https://github.com/jedisct1/minisign) can sign it.

Few people will run these checks, and none of them removes a system warning. They complement signing but don't replace it.

[GitHub's standard build machines](https://docs.github.com/en/actions/reference/runners/github-hosted-runners), including macOS ones, are free and unlimited for public repositories.

### Sleep, screen lock, logout and shutdown

| Event | macOS | Windows | Linux |
|---|---|---|---|
| Sleep | [`willSleepNotification`](https://developer.apple.com/documentation/appkit/nsworkspace/willsleepnotification), up to 30 seconds | [`PBT_APMSUSPEND`](https://learn.microsoft.com/en-us/windows/win32/power/pbt-apmsuspend), about 2 seconds | [`PrepareForSleep`](https://systemd.io/INHIBITOR_LOCKS/) with a delay lock, 5 seconds by default |
| Screen lock | No documented event | [`WTS_SESSION_LOCK`](https://learn.microsoft.com/en-us/windows/win32/termserv/wm-wtssession-change) | [`LockedHint`](https://www.freedesktop.org/software/systemd/man/latest/org.freedesktop.login1.html) changes |
| Logout and shutdown | [`willPowerOffNotification`](https://developer.apple.com/documentation/appkit/nsworkspace/willpoweroffnotification) and a quit request | [`WM_ENDSESSION`](https://learn.microsoft.com/en-us/windows/win32/shutdown/wm-endsession), [5 seconds](https://learn.microsoft.com/en-us/windows/win32/shutdown/shutdown-changes-for-windows-vista) | [`PrepareForShutdown`](https://systemd.io/INHIBITOR_LOCKS/); the [Inhibit portal](https://flatpak.github.io/xdg-desktop-portal/docs/doc-org.freedesktop.portal.Inhibit.html) reports logout |
| How Go receives it | AppKit event loop, using C or [purego](https://github.com/ebitengine/purego/tree/3fc0c5fee75d22b9514d778832e130f2697698a8) (beta) | A hidden window, using `golang.org/x/sys/windows`, no C | D-Bus, using [`godbus`](https://github.com/godbus/dbus), no C |

**macOS details**

- For screen lock, the closest documented signal is [`applicationProtectedDataWillBecomeUnavailable`](https://developer.apple.com/documentation/appkit/nsapplicationdelegate/applicationprotecteddatawillbecomeunavailable(_:)), from macOS 12. In an [Apple forum thread](https://developer.apple.com/forums/thread/850327), an engineer suggests the matching "became available" notification, but says it isn't tied directly to screen lock.
- Many apps rely on an undocumented notification, `com.apple.screenIsLocked`. The name is still present in the macOS 27.2.1 login program, but Apple engineers call these notifications "implementation details rather than API". It could stop working without notice.
- The forum threads sit behind a human check, so they were read only as search excerpts.
- [Fast user switching](https://developer.apple.com/documentation/appkit/nsworkspace/sessiondidresignactivenotification) and [display sleep](https://developer.apple.com/documentation/appkit/nsworkspace/screensdidsleepnotification) have documented notifications, and both are reasonable moments to lock.
- An [archived Apple guide](https://developer.apple.com/library/archive/documentation/MacOSX/Conceptual/BPSystemStartup/Chapters/Lifecycle.html) says that at logout, background processes get a quit request and are then killed without a wait. Whether that applies to an app hidden from the Dock is unverified, so assume there is no time.

**Windows details**

- Go's [`os/signal`](https://pkg.go.dev/os/signal@go1.27.5#hdr-Windows) reports logout and shutdown only to console programs. It isn't enough here, because Windows [doesn't send those events](https://learn.microsoft.com/en-us/windows/console/setconsolectrlhandler) to programs that load its user interface libraries. Microsoft's advice is to create a hidden window.
- The window must be a normal hidden one. Message-only windows [don't receive broadcasts](https://learn.microsoft.com/en-us/windows/win32/winmsg/window-features).
- The app must ask for lock events with [`WTSRegisterSessionNotification`](https://learn.microsoft.com/en-us/windows/win32/api/wtsapi32/nf-wtsapi32-wtsregistersessionnotification). On PCs that support connected standby, it must also [register for sleep events](https://learn.microsoft.com/en-us/windows/win32/w8cookbook/desktop-activity-moderator).
- `fyne.io/systray` [calls its exit function](https://github.com/fyne-io/systray/blob/fd428cd3214656deb9ecfd5691a8324ae669156d/systray_windows.go#L320-L326) at logout, but doesn't pass on sleep or lock events. Deer Dairy needs its own hidden window for those.
- An app without a visible window [can't delay shutdown](https://learn.microsoft.com/en-us/windows/win32/shutdown/shutdown-changes-for-windows-vista) beyond the 5 seconds.

**Linux details**

- Listening for sleep without a delay lock is [a race the app can lose](https://systemd.io/INHIBITOR_LOCKS/).
- `LockedHint` is set by the desktop. [GNOME Shell](https://gitlab.gnome.org/GNOME/gnome-shell/-/blob/119761e55a61a56d1098ef1bb402cd7da60bf3cf/js/ui/screenShield.js#L180) and [KDE](https://invent.kde.org/plasma/kscreenlocker/-/blob/5d4c9db9121e9ba54f8521eb38d9d9614e204a1d/logind.cpp#L195) both set it. Other desktops may not.
- These signals need systemd's login service, or a compatible one.

**Idle timer.** Go's internal clock [stops during sleep on some systems](https://pkg.go.dev/time@go1.27.5#hdr-Monotonic_Clocks). A 10-minute timer could therefore outlast a whole night. Compare wall-clock times, and check again on every request and after waking.

### Where app data lives

| System | Journal | Go standard library |
|---|---|---|
| macOS | [`~/Library/Application Support/<bundle ID>`](https://developer.apple.com/library/archive/documentation/FileManagement/Conceptual/FileSystemProgrammingGuide/FileSystemOverview/FileSystemOverview.html) | `os.UserConfigDir` |
| Windows | [`%LOCALAPPDATA%`](https://learn.microsoft.com/en-us/windows/win32/shell/knownfolderid) | `os.UserCacheDir`, despite its name |
| Linux | [`$XDG_DATA_HOME`, or `~/.local/share`](https://specifications.freedesktop.org/basedir/latest/) | None; read the variable directly |

- [`os.UserConfigDir`](https://pkg.go.dev/os@go1.27.5#UserConfigDir) isn't right everywhere. On Windows it returns the roaming folder, and on Linux the settings folder.
- On Linux, `$XDG_RUNTIME_DIR` is the place for the lock file and the handover file.
- Never store the Journal next to the program. macOS sometimes [runs downloaded apps from a random, read-only location](https://support.apple.com/guide/security/gatekeeper-and-runtime-protection-sec5599b66df/web).
- **Data loss risk with MSIX:** Windows redirects new files in `AppData` to a private location that it [can clean up on uninstall](https://learn.microsoft.com/en-us/windows/msix/desktop/desktop-to-uwp-behind-the-scenes). Uninstalling a Store version could delete the Journal. If the Store is ever used, keep the Journal outside `AppData`.
- An ordinary installer should also leave the Journal in place when uninstalling, and say so.

## Open questions

1. How does the app report an error before the browser UI is available, such as a locked or unreadable data folder? With no window or terminal, the choices are a native dialog on each system or a local error page opened in the browser.
2. Is the author willing to have their legal name on signatures? SignPath is the only direct-download option here that avoids it, and only on Windows.
3. Should v1 ship on Windows unsigned, given that SignPath needs an existing release?
4. Can the Journal stay unlocked while the screen is locked if macOS doesn't report the lock? This is one for [#10](https://github.com/papito/deerdairy/issues/10) and #23.
5. Who checks the Windows and Linux builds, since only macOS is tested by hand? Signing, installers, tray icons and sleep events are hard to cover with automated tests.

## Not verified

- Every Windows and Linux behavior here comes from documentation or source code, not from a test.
- The macOS warning steps come from Apple's pages. No unsigned download was opened to confirm them.
- Whether SignPath, Certum or Flathub would accept this project.
- Whether Certum's cloud signing can run in CI without a person.
- Logout behavior on Linux desktops beyond what the Inhibit portal describes.
