# Step 8: First public release

## In plain words

The app works for its author. Now strangers have to be able to install it, understand it and trust it. This step is mostly checking, explaining and asking others to look for mistakes.

## Goals

- Someone who has never heard of the project can install it and knows what it protects and what it does not.
- People who understand encryption have looked at the format and the security, and what they found is fixed.
- Version 1.0.0 is published.

## Before starting

- Steps 1 to 7 are finished. If speech to text is not good enough yet, the author can decide to release without it.
- **By hand, before task 1:** the author chooses the final colors for both themes and the 12 tags.
- The author has used the app for a real journal for at least a month.
- Read "Releases", "Tests" and "To confirm along the way" in the [spec](../docs/spec.md).
- Each task is one commit unless it is marked **by hand**.

## Decisions made here

- **A month of real use comes first.** It is the best test of backups, locking and upgrades, and it costs nothing.
- **The review comes before the accessibility and release checks are repeated,** because its fixes can change the app.

## Tasks

### Group A: Final look

1. **Apply the final colors.** In the one place where colors are named.
   *Done when* all text has a contrast of at least 4.5:1, checked by a test, and the playground's placeholder colors are gone.

### Group B: Explaining it

2. **Write the user guide.** Installing on each system with the warnings people will see, the passphrase and recovery key, backups, restoring, exporting, and moving to a new computer.
   *Done when* someone else can install the app and restore a backup using only the guide.
3. **Write down what is protected.** In plain words first, then for experts: what is encrypted, what stays visible, what is not covered, full-disk encryption, and a browser profile without extensions.
   *Done when* it matches the spec's "Security" section and claims no audit.
4. **Prepare the repository for strangers.** README, how to report a security problem, how to build and contribute, how to verify a download, third-party licenses and a change log.
   *Done when* a fresh copy can be built and tested by following the README on each system.
5. **Offer a problem report.** In settings, and when an upgrade fails. It has the app version, operating system and recent log lines, and is copied only after the writer has seen it.
   *Done when* the report contains nothing from the journal, checked with recognizable text.

### Group C: Asking others

6. **Ask for a review of the format and security** (**by hand**). The author decides whom to ask and where to post. Give people `docs/format.md`, the security page and the Python reader.
7. **Fix what the review finds.** One commit per finding, each with a test. A change to the format needs an upgrade step.
   *Done when* every finding is fixed or answered in public.

### Group D: Checks

8. **Check accessibility on every screen.** Automated checks, then keyboard, 200% zoom, 320 px, less motion, and a session with VoiceOver.
   *Done when* no known WCAG 2.2 AA problem is left, or it is listed openly.
9. **Run all release checks automatically.** Sample journals, the Python reader, speed at full size, installers, and the leak test, as one workflow that must pass before a release.
   *Done when* a release cannot be published while one of them fails.

### Group E: Release

10. **Prepare 1.0.0.** Version, change log and release notes, including that Windows shows a warning.
    *Done when* a release candidate passes the checks from task 9.
11. **Go through the manual checks** (**by hand**), on the release candidate. Second launch, sleep, screen lock, logout, menu bar, VoiceOver, Japanese and Chinese input on macOS, and one full round on Windows and Linux. A problem found here means a new candidate.
12. **Publish** (**by hand**). The author publishes the release and decides where to announce it. Afterwards, apply to SignPath Foundation for free signing on Windows.

## Not in this step

Homebrew, Flathub, the Microsoft Store and other languages.
