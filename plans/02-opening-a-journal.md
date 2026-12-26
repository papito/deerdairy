# Step 2: Opening a journal

## In plain words

This step builds the front door. You start the app, choose a passphrase, and later unlock and lock the journal. The room behind the door is still empty. Most of the work is making sure that nobody else can use the door, not even another website or program on the same computer.

## Goals

- The app starts, opens the browser, and sets up a journal with a passphrase and an optional recovery key.
- Only a tab where the passphrase was entered can reach the journal.
- The journal locks by itself, and the app never keeps running unnoticed.
- The UI has its foundation: design values, themes, translations and tests in three browsers.

## Before starting

- Step 1 is finished.
- Read "Security", "Starting, locking and quitting", "Local server", "User interface", "Architecture" (with "Settings" and "Logging") and "Tests" in the [spec](../docs/spec.md).
- Each task is one commit with its tests. Tasks that are only about screens do not need tests written first.
- Every task logs the events the spec lists for what it builds, and adds its feature to the test from step 1 that searches the disk for readable text.
- Groups A to C go in order. D can start once task 4 is done. E comes after all of them.

## Decisions made here

- **Bundle ID:** `io.github.papito.deerdairy`. It names the data folder on macOS, so it is hard to change once a journal exists. **The author should confirm it before task 1.**
- **The `journal` package starts here** with one job: managing the settings kept in the journal, such as the time until it locks.
- **Activity:** a page reports typing, clicking and scrolling at most every 30 seconds.
- **For now, the app is started from a terminal.** Noticing a second double-click on macOS needs the app bundle from step 6. A second start from a terminal already works here.

## Tasks

### Group A: The app and its files

1. **Find the data folder and allow only one running copy.** The right folder for each system, readable only by the user, with a file lock.
   *Done when* two starts at once leave one running, and a crash leaves no lock behind.
2. **Read and save `settings.json`.** Typed fields with defaults, saved under a temporary name and renamed. A damaged file is kept as `settings.damaged.json`. Includes `--data-dir`, `--log-level` and `--no-browser`.
   *Done when* a damaged file keeps its valid fields, the rest get defaults, and there is a message for the page.
3. **Write logs without content.** Up to three files of 5 MB. Types that hold content print as "[hidden]". Messages from before the file opens are kept and written later.
   *Done when* logging a value that contains content never shows it, including inside an error and after a crash.

### Group B: The local server

4. **Serve on a kept port with strict checks.** `127.0.0.1` only, a random port that is remembered and, on Windows, claimed exclusively. `Host` and `Sec-Fetch-Site` checks and the headers from the spec on every response. Requests are logged by route pattern.
   *Done when* one table of tests shows that a wrong host, another site and another port are refused, for `GET` too.
5. **Give out sessions.** The one-time launch token, the secret for a locked session, the second secret after unlocking, and longer waits after five wrong tries.
   *Done when* used and expired tokens are refused, a locked session can do only what the spec lists, and locking ends the second secret but not the first.
6. **Start the app and open the browser.** Take the lock, read the settings, start the server, then open the page for setup, for unlocking, or for a problem. A second start asks the first to open a tab, using a token that allows nothing else, then exits.
   *Done when* a second start opens a tab in the running app, its token is refused for everything else, and `--no-browser` prints the address instead.

### Group C: Opening and closing

7. **Unlock and lock in one place.** `app` holds the one open journal. Unlocking builds everything before showing any of it. Locking waits for pages and running work, closes the journal and drops the keys.
   *Done when* a failure at any point of unlocking leaves nothing open, and requests during locking are either finished or refused.
8. **Tell pages about locking.** An event stream read with `fetch` for visible pages, and a check once a minute for hidden ones.
   *Done when* locking in one tab clears another visible tab right away.
9. **Lock when nobody is there.** The idle time by the wall clock, the last closed tab, and tabs that stop answering. Jobs the writer started count as activity, but Lock, sleep and Quit stop them.
   *Done when* tests that move the clock lock at the right moment, including after a sleep, and a job stopped by Lock leaves nothing half finished.
10. **Make every way of quitting work the same.** The Quit button, signals, and 30 minutes locked with no tab all lock first and end within four seconds.
    *Done when* each of them closes the journal cleanly, and a request to quit still gets its answer.

### Group D: UI foundation

11. **Set up the Svelte UI and embed it.** Svelte 5, TypeScript, Vite, a pinned lockfile without install scripts, the built files committed, and a notices file. CI rebuilds the UI and compares the result with the committed files.
    *Done when* `go build` works on a computer without Node, and CI fails if the built files are out of date.
12. **Add design values, themes and basic controls.** The spec's measurements and all colors as named values in one place, light and dark, buttons, fields, dialogs and messages. Placeholder colors come from the playground.
    *Done when* one page shows every control in both themes, and nothing clickable is smaller than 24 by 24 px.
13. **Prepare for translation.** Paraglide with English, dates and plurals from `Intl`, codes instead of sentences from the server, and a test language with longer text.
    *Done when* a missing message fails the build.
14. **Test the UI in three browsers.** Playwright with Chromium, Firefox and WebKit against the real program, with accessibility checks and a check that the security policy reports nothing.
    *Done when* this runs in CI. If Firefox cannot run on the author's Mac, CI is where it is tested.

### Group E: Screens

15. **Check and generate passphrases.** At least 15 characters, with common passphrases, repeated characters and simple sequences refused. Six random words from the EFF list.
    *Done when* a table of good and bad examples passes, and the generator uses a secure random source.
16. **Set up a journal.** The passphrase with its three warnings, then the recovery key: copy, print or save, type one group back, or skip with a second click. The warning about browser extensions follows.
    *Done when* a new journal can be made with and without a recovery key, using only the keyboard.
17. **Unlock.** The unlock screen, with longer waits after wrong tries. Once the journal is open, the app shows when it last changed.
    *Done when* a wrong passphrase is explained, and nothing about the journal is shown before it is open.
18. **Get back in with the recovery key.** "Forgot your passphrase?", typing the key with typos pointed out, and choosing a new passphrase. The app then offers to replace the key.
    *Done when* a forgotten passphrase can be replaced, and the old one no longer works.
19. **Start a new journal, or switch to one that was set aside.** Offered under "Forgot your passphrase?". The locked journal is moved aside, and the app says where it is.
    *Done when* a journal that is set aside is never deleted, and switching back and forth keeps both.
20. **Change secrets and the lock time in settings.** Change the passphrase; make, check, replace or remove the recovery key; choose 5, 10, 30 or 60 minutes. The warning about browser extensions stays available under Privacy.
    *Done when* each change asks for the current passphrase where the spec says so, and changing the passphrase or key says that older copies still open with the old one.
21. **Clear a page that has lost its server or that the writer has left.** After quitting, after a crash, and when the browser keeps the page for its Back button.
    *Done when* going back to such a page never shows content.

## Not in this step

Restoring a backup and choosing a backup folder during setup (step 4), checking for new versions, the menu bar icon and sleep events (step 6).
