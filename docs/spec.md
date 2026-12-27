# Deer Dairy v1 spec

Deer Dairy is a private, encrypted journal that one person keeps on their own computer. It is a Go program that runs a small local server and shows the journal in its own window, or in the browser on Linux.

Terms are defined in the [glossary](../GLOSSARY.md). Decisions that would be hard to reverse are explained in the [ADRs](adr/).

## Goals

- Writing is quick and calm, and nothing typed is lost.
- The files are useless to anyone without the passphrase or recovery key.
- The journal stays readable for decades, with or without the app.
- Strangers can install it and check what it does. The code is open under GPL-3.

It runs on macOS, Windows and Linux, with one person, one passphrase and one journal in use per installation.

**Not in v1:** sync, phone apps, sharing, several people on one installation, AI features other than speech to text, importing from other apps, playing video or audio, cloud backup services, and unlocking with a passkey or hardware key.

## Using the journal

### Entries

- An entry has text, attachments, tags or any mix of them. A completely empty one is never saved. There is no title: lists show the first line of text, or something like "3 photos".
- An entry belongs to one calendar day, with no time or time zone, and a day can have any number of entries. A new entry gets today's date or the day that is open. The writer can change the entry date to any day, including future ones.
- The time an entry was created and last edited is recorded with the local time zone and cannot be changed. Entries within a day are in the order they were created. An entry shows when it was written if that was on a different day from its entry date.

### Text

- Text is stored as CommonMark 0.31.2 with strikethrough and task lists. Each entry records this dialect as `commonmark-0.31.2+strikethrough+tasklist`.
- The writer can use headings, bold, italic, strikethrough, links, lists, task lists, quotes, code, divider lines and images. The editor hides the Markdown symbols. Enter starts a paragraph, and Shift+Enter starts a new line.
- Text the app does not format, such as a Markdown table or HTML, is shown as plain text and kept unchanged. HTML is never run.
- Links can use only `https`, `http` and `mailto`. Images from the web are never loaded. When web content is pasted, remote images are dropped and links of any other kind become plain text before anything is stored. Pasted or dropped plain text keeps every character and line break, so Markdown symbols in it do not become formatting. When that text has white space at the end of a paragraph or heading, which Markdown would drop, it is stored as character references, such as `&#x20;` for a space. The one exception is text pasted into a heading: a line break at its end is lost, because a heading is a single line. White space typed at the end of a paragraph or heading is not kept when the entry is opened again, and an entry with only white space counts as empty.
- The first line shown in lists is the first block that has text, without its Markdown symbols.
- Opening an entry never rewrites it.

### Saving and past versions

- Saving is automatic: one second after typing pauses, at least every five seconds while typing continues, and when the page is hidden. If the computer stops without warning, at most about five seconds of typing is lost.
- An editing session lasts from opening an entry until the writer leaves it or the journal locks. The text, tags and list of attachments from before each session are kept as a past version for at least 30 days. The writer can restore one, or clear them at any time.
- If the same entry is open in two tabs, the out-of-date one stops saving, says why, and lets the writer copy the text or load the newer version. If the journal locks first, the unsaved text is kept as a past version, or as a new entry if the original is gone, and the app says so after the next unlock.
- If the disk is full, the page says at once that nothing can be saved and offers to copy the text. Text that is still unsaved when the journal locks is lost.

### Deleting

- Deleted entries and tags go to Recently deleted. They can be restored for at least 30 days, or deleted for good sooner. A restored entry returns to its original entry date.
- Emptying an entry moves it to Recently deleted as it was when it was opened. A new entry that is emptied in the same session just disappears.
- Deleting an entry for good also deletes its past versions. The confirmation says that the entry can remain in backups for about three months, and offers "Remove from backups too".
- Deleted entries and past versions do not appear in the calendar, date ranges or search.

### Tags

- A tag has a unique name of up to 50 characters, ignoring capitals, and optionally one of 12 colors, one emoji, or both. Tags are a flat list. A new journal has none, and unused tags stay until they are deleted.
- Tags belong to entries and are kept beside the text. `#work` in the text is just text. Typing a new name in an entry's tag field creates the tag.
- A new name, color or emoji applies everywhere at once, including past versions and Recently deleted.
- **Merging:** renaming a tag to a name that is taken offers to merge the two. The tag that already had the name keeps its look and is added to every entry that has the renamed tag, including past versions and deleted entries. The renamed tag goes to Recently deleted under its old name. Restoring it puts it back on its old entries without removing the tag it was merged into.
- **Deleting:** the app first says how many entries use the tag, and how many of those have nothing else. The entries with nothing else go to Recently deleted with the tag and return with it. Deleting a tag for good also deletes every deleted entry and past version that has nothing else.
- **Restoring an entry or past version that used a deleted tag** brings back the entry or version without the tag. The tag reappears there if it is restored later. If the entry would otherwise be empty, the tag is restored everywhere, and the app says so first.
- **Restoring a tag whose name is in use again** adds the newer tag to the old tag's entries and removes the old tag.
- Adding or removing a tag on one entry counts as editing it. Renaming, merging or deleting a tag does not, and creates no past versions.

### Attachments

- Files of any type can be attached, up to 500 MB each. The original is never changed, including photo metadata.
- JPEG, PNG, GIF, WebP and AVIF images are shown, after checking the file's content and not just its name. HEIC is shown where the browser supports it. Images sit in the text, as `![description](attachments/<id>.jpg)`, or below it. The description is optional, and only an image in the text can have one. The size is not stored. An image that a browser cannot show appears as a card. A pasted image becomes an attachment. If the clipboard also has text, as when copying from a word processor, only the text is pasted.
- An image that is pasted or dropped in the text goes there. Any other added file goes below the text. The writer can move an image from one place to the other. An image that is deleted from the text is removed from the entry.
- Every image in a text is also in the entry's list of attachments, because only that list keeps the file. If the text shows an attachment that is not in the list, for example after pasting from another entry, saving adds it. If that attachment has since been deleted, the text is still saved, and the image appears as a damaged file. A text with an image from anywhere else is refused.
- Files are added one after the other. Meanwhile, the writer can keep writing, and the entry is saved. A writer who leaves the entry before all files are added is asked first. If the journal locks for another reason, files that are not added within two seconds are lost, and the app says so.
- Everything else, including video, audio, PDF, HTML and SVG, is shown as a card with its name, type, size and a Save button. Saving puts an ordinary, unencrypted copy in the downloads folder, and the app says so. Images can be saved from their larger view.
- Several entries can use the same attachment. It is kept while any entry, past version or deleted entry uses it. When nothing uses it anymore, it is deleted for good at the next unlock, or earlier if the writer deletes older backups. Nothing is deleted this way while the journal is damaged, or for 30 days after a repair, unless the writer deletes the copy from before the repair sooner.

### Browsing and search

- The writer can look at a day, a date range, search results, one entry, or Recently deleted.
- Search covers entry text as it is shown, descriptions of images, and attachment names, but not the addresses of links. It shows results while the writer types. Every word must match, in any order. The last word also matches the beginning of a longer word. Capitals and accents are ignored, and English word forms match each other.
- Quotes find an exact phrase. Typographic ones such as “ ”, « » and 「 」 work too. Other punctuation only separates words, so no input causes an error. Words typed without a space between them, such as `well-known`, must follow each other in the text. Text without any word finds everything that matches the filters. Only the first 500 characters count.
- Results can be narrowed by any number of tags and a date range, and must match all of these filters. Filters work without search text too. Typing part of a tag's name offers it as a filter.
- Results are listed newest first by entry date, with the matching words highlighted. Each shows its first line, the names of up to three matching attachments with the number of the others, and, if the first line does not have every match, the text around the first other match. Names that match a word that is not shown yet come first.

### Speech to text

- The writer presses a button, speaks, and presses it again. The text is added at the cursor as ordinary text. The audio is held only in memory and then discarded. A recording lasts up to 10 minutes. If transcription fails, the writer can try again until they leave the entry.
- Speech is always recognized on the same computer. There is no online alternative.
- The page shows clearly that it is recording. Settings explains that the Windows + H shortcut, unlike this feature, sends audio to Microsoft.
- The feature is off until the writer turns it on. The app then shows the languages, size (about 335 MB) and source of the speech model, and downloads it. It can be deleted in settings.

### Export

An export is a folder of plain files. It can cover everything, a date range, or the current search results, which can also be a list with only tags or dates.

```text
Deer Dairy export 2026-12-24/
  README.txt
  journal.json
  2026/
    2026-12-24.md
    2026-12-24 (2).md
    attachments/
      lake.jpg
```

- Each entry is one Markdown file. Its header lists the entry date, when it was written and last edited, its tags and its attachments. Attachments that are not in the text follow it after a line: images as images, and other files as links.
- Attachments keep their original names, with a number added when two are the same, and the addresses of images in the text are changed to match. Names that some systems do not allow are adjusted, and an image without an image extension gets one. The entries of a year share one copy of an attachment.
- `journal.json` holds the same content in one structured file, with tag colors and emojis. Its texts are unchanged, so the address of an image has the identifier under which the attachment is listed.
- The entries are chosen when the export starts. An entry that changes before its turn is exported in its new form, and one that is deleted before its turn is left out. If there are no entries to export, no folder is made, except when the writer exports everything.
- An export of a date range or of results has only the tags that its entries use. Its README names the dates and says that a search or tags were used, but not which ones, because the writer may give the folder to someone else.
- Past versions and Recently deleted are left out, and the app says so. The README says how many items in the whole journal are damaged. If an attachment cannot be read, the export goes on without it, and the README, the entry and the app say so.
- Before exporting, the app warns that the files are not encrypted, that photos may include their location, and that a synced folder will upload them. It does not ask for the passphrase again.
- The export is written under a temporary name, renamed when complete, and never replaces a folder.

## Security

### What is protected

- **Content is encrypted:** text, entry dates, tags, and attachments with their names and types.
- **Damage and tampering are noticed:** the app detects any part that was altered, swapped, removed, or replaced on its own with an older version, and says what is affected.
- **Nothing readable is left elsewhere:** not in logs, temporary files, the search index, crash reports or the browser's cache. Only an export or a saved attachment is readable.
- **An open journal is available only to the tabs where it was unlocked.** Other programs, other accounts and websites are refused. The one known exception is described under [Port](#port).

### What is not

- **Visible without the passphrase:** roughly how many entries and attachments there are, their approximate sizes, when files changed, and which records differ between two copies. See [ADR 0001](adr/0001-journal-files-reveal-counts-and-sizes.md).
- **Not covered:** malware running as the user, administrators, browser extensions that can read every page, an older genuine copy of the whole journal put in place of the current one, memory that the operating system writes to disk, and being forced to reveal the passphrase.
- After unlocking, the app shows when the journal last changed, which helps the writer notice an older copy. The documentation recommends full-disk encryption.
- Where the journal is shown in the browser, a warning about browser extensions appears once, after a journal is created, and stays in settings under Privacy. It suggests a separate browser profile without extensions.

### Passphrase

- It has at least 15 characters, with no rules about digits or symbols. Common passphrases, repeated characters and simple sequences are refused.
- The app can generate one from six random words of the EFF long word list (about 77 bits).
- There is no hint. Changing the passphrase requires the current passphrase or the recovery key, even while the journal is open.
- Before choosing a passphrase, the writer is told that only the passphrase or a recovery key can open the journal, that nobody can reset it, and that a backup needs the same passphrase or key.

### Recovery key

- It is a code of 28 characters in seven groups of four, without lookalike characters. It holds 128 random bits and a 12-bit check for typos.
- It is offered during setup. Skipping it takes a second click on "If I forget my passphrase, my journal is lost for good." It can be made later in settings.
- The writer can copy, print or save it, with a warning not to keep it on the same computer. They type one group back before setup finishes. The app cannot show it again.
- A new key works only once the journal is created with it, or once it is added to the journal. The app, the printed page and the saved file say so. A writer who has copied, printed, saved or written down the key and leaves before that is told that it will never work.
- Using it requires setting a new passphrase. If the journal is damaged, it first opens for reading and repair, and the new passphrase follows. The key keeps working, and the app offers to replace it.
- Settings can check, replace or remove it. Making one later, replacing it and removing it all require the current passphrase, because each re-encrypts the journal.
- After a passphrase or key changes, the app says that older copies and backups still open with the old one.
- "Forgot your passphrase?" on the unlock screen leads to the recovery key, to starting a new journal, and to any journal that was set aside.
- If the passphrase and key are both lost, the app offers to start a new journal. The locked journal is moved aside and never deleted, and the writer can switch back to it.

## Storage and encryption

This section fixes the design. The exact bytes are documented in `docs/format.md`, which is written together with the code in the first build step.

### Files

```text
<data folder>/
  settings.json
  journal/
    journal.db
    attachments/<random>
    checks.json           how far the attachments were checked, and which are damaged
  set-aside/<date>/       journals that were moved aside
  repair/<date>/          copies kept before a repair, for 30 days
  backups/                used when no backup folder is available
  models/                 the speech model
  logs/
```

The data folder is `~/Library/Application Support/<bundle ID>` on macOS, `%LOCALAPPDATA%\Deer Dairy` on Windows and `$XDG_DATA_HOME/deerdairy` on Linux (`~/.local/share/deerdairy` if that is not set). Only the user can read it.

### Database

`journal.db` is an ordinary SQLite file, opened with `modernc.org/sqlite`. The app encrypts the contents itself.

| Table | Readable | Encrypted |
|---|---|---|
| `records` | Random 16-byte identifier | Version number and content, as JSON: an entry, tag, past version, attachment details, the settings kept in the journal, or when the last good backup was made |
| `groups` | Number from 0 to 255 | Version number, and the identifier, record version and short description of every record whose identifier starts with that byte |
| `top` | Nothing | Version number, the version of every group, the time of the writer's last change, and a checksum of the key slots |
| `keys_a`, `keys_b` | Random journal identifier, format version, oldest app version that can open it, salt, Argon2id settings | The master key, locked with the passphrase and, if there is one, with the recovery key. The content version with the oldest app version that can open it, and the public key made from the recovery key |

- `groups` and `top` form the **protected summary**. Every save writes the record, its group and `top` in one transaction. The short description of an entry is its date, so the app can name what is missing.
- Entries refer to tags and attachments by identifier.
- The journal identifier is readable so that the app can tell which backups belong together without opening them. It says nothing about the writer or the content.
- `keys_a` and `keys_b` are the same and are updated in the same transaction. If one is damaged, the other is used to repair it. Apart from the time of the writer's last change, they hold everything that could not be rebuilt from the records.
- SQLite settings: rollback journal, `synchronous=EXTRA`, `fullfsync=1`, `secure_delete=ON`, `temp_store=MEMORY`, and one connection. The database is one complete file whenever no save is running.

### Keys and ciphers

| Purpose | Choice |
|---|---|
| Records, summary and attachments | AES-256-GCM with random nonces |
| Passphrase to key | Argon2id with 256 MiB, 3 passes and 4 threads |
| Separate keys for separate purposes | HKDF-SHA-256 |
| Recovery key slot | HPKE with ML-KEM-768 and X25519 |

All but Argon2id come from Go's standard library.

- A random master key encrypts everything. The passphrase and the recovery key each unlock it.
- The passphrase is normalized (Unicode NFC) first. Argon2id settings below the fixed minimum or above a safe limit are refused.
- Each encrypted piece is authenticated together with its kind and identifier, so it is refused if it is moved anywhere else.
- Changing the passphrase or recovery key makes a new master key and re-encrypts every record in one transaction. Nothing encrypted with the old keys stays in the database file, not even in unused space. The journal holds a public key made from the recovery key, so this works without the recovery key itself. See [ADR 0002](adr/0002-changing-a-secret-re-encrypts-the-journal.md).

### Attachments

- Each attachment is one file with a random name, encrypted with its own random key in 1 MiB pieces. Each piece is authenticated with the attachment's identifier, its position and the number of pieces.
- The key, original name, type, size and checksum are in an encrypted record.
- Files are encrypted as they arrive and are never on disk unencrypted. Thumbnails are made in the browser and stored as encrypted files of their own. They are at most 480 px wide and high. They are JPEGs, or PNGs if parts of the image are transparent. A damaged or missing thumbnail is made again and does not count as damage. If a thumbnail cannot be stored, the page shows the original.

### Writing safely

- The app decrypts what it just encrypted and compares it before saving.
- **Adding an attachment:** write a temporary file, flush it, rename it, flush the folder, then save the record. **Deleting:** remove the record first, then the file. A crash can leave an unused file, but never a missing one. Leftover temporary files are removed at the next start, and unused attachments at the next unlock, except while the journal is damaged or for 30 days after a repair.
- Changes to many entries, such as merging tags, are one transaction.

### In memory

At unlock, every record is decrypted and checked, and the app keeps what the calendar, lists and filters need in memory. The search index is also only in memory. It is built in the background with SQLite's FTS5, as two indexes: words as written, for the word being typed and for quotes, and their basic forms for all other words. Text without spaces between words, such as Chinese, Japanese and Thai, is indexed in overlapping pairs of characters. So is Korean, because it adds endings to words. Until the index is ready, search says so and everything else works.

### Size and speed

The app is designed for 50,000 entries averaging 300 words, with no hard limit. Measured on an Apple M5 Pro with that many entries, 10,000 past versions, and 2,000 images with their thumbnails:

| Step | Measured | Limit in tests |
|---|---|---|
| Read, decrypt and check every record, and confirm that every attachment exists | 0.7 s | 3 s |
| Save an entry | 12 ms | 100 ms |
| Search | 1 to 40 ms | 200 ms |
| Build the search index in the background | 7.3 s, 84 MB | – |
| Back up, with every attachment already copied | 0.5 s | – |
| Re-encrypt every record, without attachments | 2.0 s | – |

Saving mostly waits for the disk. If the disk is slow, the speed test lets a save take up to ten times the average time of flushing a new file, even if that is more than 100 ms.

## Starting, locking and quitting

### Start

1. Take a file lock on the data folder. If another copy holds it, ask that copy to show its window or open a tab, then exit.
2. Read the settings and start the server on `127.0.0.1`.
3. Open the window or the browser on the setup screen, the unlock screen, or a page that explains a problem.

The running copy leaves its address and a random token in a file only the user can read. That token can only show the window or open a tab. If the server cannot start, the app shows a native dialog, or a local error page on Linux.

### Window

- On macOS and Windows, the journal has one window, which uses the system's web engine: WKWebView or WebView2. On Linux, and on Windows without WebView2, it opens in a browser tab.
- The window shows only Deer Dairy's own page and stores no website data on disk. Links open in the browser.
- Closing the window locks the journal first, because otherwise the last words typed would be lost. If a change could not be saved, the app asks before closing. The app keeps running, and Open in its menu shows the window again.
- The app adds what the web engine does not do by itself: printing, saving and choosing files, and access to the microphone.

### Setup

1. Start a new journal, or restore one from a backup.
2. Choose or generate a passphrase.
3. Make a recovery key, or skip it.
4. Choose a backup folder, or decide later.
5. Decide whether the app may check for new versions.

### Unlock

Derive the key, check every record, run any upgrade, then open the journal in one step. A wrong passphrase, an unreadable database or a failed upgrade leaves it locked. If only some items are damaged, it opens for reading (see [Damage and repair](#damage-and-repair)).

### Lock

The journal locks when:

- the writer chooses Lock
- nothing has been typed, clicked or scrolled for 10 minutes by the wall clock (the choices are 5, 10, 30 and 60 minutes, and it cannot be turned off)
- the computer sleeps, the screen locks or the user switches accounts, where the system reports it
- the window is closed
- the last tab has been closed for a minute, or no tab has contacted the app for three minutes

Recording speech counts as activity, and so does an export, restore, backup, check or repair the writer started. Lock, sleep and Quit stop such a job, which leaves nothing half finished.

Locking happens in this order:

1. Visible pages save what is waiting and clear themselves. The app waits up to two seconds for them.
2. Running work gets one more second to finish.
3. The app closes the journal and discards the keys. Hidden pages clear themselves within about a minute, or as soon as they are shown.

### Quit

- Quit, logout and shutdown all lock first and then exit, within four seconds.
- The app quits by itself after being locked with no window or open tab for 30 minutes.
- Open, Lock and Quit are in a menu bar or tray icon. Lock and Quit are also on the page, because some Linux desktops show no icon.

### Upgrades

- The format version (encryption and key slots) is readable before unlocking. The content version (what is in the records) is encrypted. Each is stored with the oldest app version that can open it.
- An upgrade runs right after unlocking: check every record, make and check a backup, run all missing steps in one transaction, check again. If it fails, nothing has changed. The app offers to try again, copy a problem report, or get the previous version.
- Steps are Go functions in one numbered list. They do not use current data structures and are never removed. Attachments are never rewritten.
- The app refuses a journal that is newer than itself, says which version is needed, and changes nothing. It can tell from the format version before asking for the passphrase, but from the content version only after unlocking.
- The only way back is the backup made before the upgrade.

## Backups and repair

### Backups

- Backups go to a folder the writer chooses, such as an external drive or a synced folder. Without one, they go to the data folder, with a reminder that this does not protect against losing the computer.
- The app makes a backup after unlocking if the last one is more than a day old and the writer changed something, before every upgrade, and when asked. It checks the database and every newly copied attachment right away. Once a month, it reads the backups' copies of the journal's attachments in full. If a copy is damaged or missing, the app copies the attachment again. If that fails, it tells the writer. It does not check attachments that only older backups have.
- It keeps the last 7 daily, 4 weekly and 3 monthly backups. The one made before an upgrade is kept for 30 days in addition.
- A backup is a copy of the database. All backups in a folder share one set of encrypted attachments, each copied once. A backup that was stopped goes on with the attachments that are not copied yet.
- A list beside each backup names the attachments it uses, so that the app can tell without old passphrases which files no backup needs. The app keeps such a file for at least a week after it was copied, because another computer or a sync service may still be adding the backup that needs it. Only "Remove from backups too" deletes it at once. If any list is missing or damaged, or a sync service has not downloaded a backup, nothing is deleted. The [format](format.md#backups) describes the lists.
- A thumbnail that is damaged or missing is left out of a backup, and so is any file that a restore finds damaged. A file that a restore cannot read may still be intact, for example if the drive was disconnected meanwhile. In that case, the restore fails and changes nothing. The writer can then choose to restore without the files that cannot be read. The restored journal shows them as damaged attachments. The app refuses this while the folder itself cannot be read. A backup that has no attachments folder from the start is restored without attachments. If an attachment of the journal turns out to be damaged, there is no new backup.
- Each backup carries the identifier of its journal. The journal remembers which backups should exist and says when one is missing, or when the folder has been unavailable for a week. It never deletes backups of another journal, and keeps backups this copy of the journal did not make, such as those found after a restore, for 30 days before the usual rules apply.
- If the folder is unavailable, daily backups wait. A backup needed for an upgrade goes to the data folder.
- "Remove from backups too" and the offer shown after changing a passphrase or key both make a new backup, then delete the older ones with the files that only they used, and any repair copies. Before that, the app deletes the attachments that nothing uses anymore, so that they are not in the new backup. The app first says if this removes the way back from an upgrade.

### Damage and repair

Every unlock checks every record and confirms that every attachment exists with the right size. Attachments are read in full once a month in the background, and when the writer chooses "Check journal now", which also reads the records again.

- The monthly check starts after unlocking and stops when the journal locks. The next one goes on after the last attachment that was read. It rests four times as long as it reads, so that it does not slow down writing.
- `checks.json` remembers where to go on, when the last complete check was, and which attachments are damaged. It is not encrypted and has only times and random identifiers. It is beside the journal, and not in the settings, so that it stays with a journal that is set aside.
- If a check or a backup finds damage while the journal is open, the app says so, but the journal can still be changed, so that no text is lost. The next unlock reads those attachments again. If they are still damaged, the app treats them like any other damage.

When something is damaged:

1. The journal opens for reading only. The app lists what is affected, for example "2 entries from March 2026 and 1 photo", and shows damaged items in place.
2. **Repair from backup** brings back only those items from the newest backup that has them intact, and shows the date of each version first. Items from an older backup go through the same upgrades as the journal.
3. **Continue without them** is offered when no backup has them or the backups cannot be reached. In the second case, the app suggests connecting the backup folder first. Before the app deletes a damaged attachment, it looks for an intact copy in the backup folder and the data folder, and uses that instead. This needs no old passphrase, but the attachment's record must be intact. If the app loses access to such a folder during the repair, or cannot read some of its files, it deletes nothing and says so. If only some files cannot be read, the writer can then choose to continue without them too. The backups keep their copies until the usual rules delete them.
4. Before repairing or continuing without the damaged items, the app keeps an exact copy of the damaged journal for 30 days, so a repair can be undone.
5. If only the protected summary is damaged, the app rebuilds it from the records that pass their own check, and warns that it cannot rule out missing or older items.
6. If an upgrade is waiting too, only the repair screen is shown until the damage is dealt with.

If the journal cannot be opened at all, the unlock screen offers to restore a backup.

### Restoring

The writer picks a folder and a date, and enters the passphrase or recovery key used at that time. The backup is checked before it is used. An existing journal is moved aside. Browsers cannot tell the app where a folder is, so the app shows its own folder list for backups and exports.

## Local server

### Sessions

1. The app opens `http://127.0.0.1:<port>/#<token>`. The token works once, expires after a minute, and gives a session that is still locked.
2. The page removes the token from the address and exchanges it for a session secret, kept in `sessionStorage` and sent in the `Authorization` header. The page also gets a random value, which the server repeats later to prove that it is still the same one. The page keeps this value in `sessionStorage` too, and never sends it.
3. Unlocking gives the session a second secret, which is needed to read or change the journal. Locking makes the second secret useless. The first still works, so the writer can unlock again in the same tab. Quitting ends both.

- A locked session can only try a passphrase or recovery key, create a journal, restore a backup, or switch to a journal that was set aside. For restoring, it can list folder names and backups, but no other files.
- In the browser, several tabs can be open, each unlocked with the passphrase. Reloading or duplicating an unlocked tab keeps it unlocked. A tab without a session says to open Deer Dairy from its icon.
- After five wrong tries, each further one waits longer, up to 30 seconds. There is no lockout. Each journal has its own count, which is kept when the journal is set aside and when the writer switches back to it. While the app runs, only the correct passphrase or recovery key for that journal resets it.

### Every request

- `Host` must be exactly `127.0.0.1:<port>`.
- API and file requests, including `GET`, must have `Sec-Fetch-Site: same-origin`. Go's `http.CrossOriginProtection` is a second layer.
- There is no CORS and no WebSocket.
- Visible pages read a stream of events with `fetch` to learn when the journal locks and when the search index is ready. Hidden pages check once a minute instead, because browsers allow only six connections to one address. At the start of the stream and in the answer to each check, the server repeats the value that proves who it is. If the value is missing or wrong, the page treats the server as gone. Until the server has proved itself on the current stream or in a check, the page sends nothing that the writer typed.
- Images load from `/files/<random>`, an address made for one session. It stops working when the journal locks, and never contains the attachment's identifier or name. The address alone gives access to the file, because images and links cannot send the `Authorization` header.
- Files are saved from `/files/<random>/save` with an ordinary link, so that a large file never fills the page's memory. The link has no `download` attribute, because Safari would then leave out `Sec-Fetch-Site`. The page first asks with `HEAD` whether the server can send the file, because an error would replace the page. When a page follows such a link, Firefox and Safari end all its other requests, although the page stays open. The page therefore does not save a file while it is adding others, and it loads interrupted images again. If the server cannot send the whole file, it breaks the connection, and the browser reports a failed download.

```text
Content-Security-Policy: default-src 'none'; script-src 'self'; style-src 'self';
  img-src 'self'; connect-src 'self'; font-src 'self'; form-action 'none';
  base-uri 'none'; frame-ancestors 'none'
Cache-Control: no-store
X-Content-Type-Options: nosniff
Referrer-Policy: no-referrer
Cross-Origin-Resource-Policy: same-origin
Cross-Origin-Opener-Policy: same-origin
Permissions-Policy: microphone=(self), camera=(), geolocation=()
X-DNS-Prefetch-Control: off
```

UI files with a hash in their name can be cached. Saved attachments are also sent with `Content-Disposition: attachment` and `Content-Security-Policy: sandbox`.

### Port

The port is picked at random on first run and then kept, because browsers remember microphone permission per port. If it is taken, the app uses another for that run. On Windows, the app claims it exclusively. Another program could use the port while Deer Dairy is closed, so an open tab that loses the server, or gets answers from another program, clears itself and sends the writer to the app's icon. A program run by another account that takes the port while Deer Dairy is closed can also leave a service worker in the browser. That service worker can keep answering at Deer Dairy's address after the app is back. This risk is accepted because keeping the same port lets the browser remember the microphone permission.

### What the browser may keep

Content never appears in web addresses, page titles, `localStorage`, IndexedDB or service workers. Fields that hold content have `autocomplete="off"`. The browser's spell checker is off by default, because some browsers send text to a server, and the setting explains this. The page clears itself when the browser puts it in its back/forward cache. Browsers keep images in memory even with `no-store`, so the first answer after locking tells the browser to clear its cache.

## User interface

The mock in `playgrounds/ui-look-and-feel.html` shows this layout. It opens with different defaults. To see the chosen look, add this to its address:

```text
#layout=sidebar&wrFont=system&uiSize=15&wrSize=19&headScale=1.3&measure=89&density=compact&gap=24&margin=40&sideW=296&radius=14&surface=shadows&calTags=emoji
```

Where the mock and this section differ, this section is right.

### Layout

- **The sidebar** holds New entry, search, a small month calendar, Today and Date range, and the list of tags with how many entries use each. Choosing a tag filters by it alone, and the search field can add more tags. The sidebar stays in place while the right side changes.
- **The right side** shows a day, a date range, search results, one entry or Recently deleted. A day lists its entries in full. Opening an entry replaces the list, and Back returns to it.
- **On the calendar,** a tag is its emoji, or a colored dot when it has none. A day shows as many tags as fit and then a "+". All names appear on hover and keyboard focus. In lists, tags are colored pills with the name.
- **In a window narrower than 760 px,** the sidebar becomes a drawer. The search field is then at the top of the page instead, so that the results are visible while the writer types.
- **An image in an entry** is at most 70% of the window's height. Clicking it shows it larger. Images below the text are thumbnails, and so are all images in a day or another list. Images load only near the window, and the page reserves their space.

### Measurements

| | |
|---|---|
| Fonts | `system-ui, -apple-system, "Segoe UI", Roboto, "Helvetica Neue", "Noto Sans", sans-serif` for the interface and for writing |
| Interface text | 15 px, small text 13 px |
| Writing | 19 px, line height 1.6, up to 89 characters per line |
| Headings in entries | Each level is 1.3 times the one below: 32 px, 25 px and 19 px. Lower levels look like the third, which is bold to stand out from the text |
| Spacing unit | 3 px (compact) |
| Sidebar | 296 px |
| Between entries, page margins | 24 px, 40 px |
| Corners | 14 px |
| Edges | Soft shadows, no borders |
| Smallest clickable area | 24 by 24 px |

The writer can change the fonts and text size in settings. These are the defaults.

### Themes, keyboard and accessibility

- There is a light and a dark theme. The app follows the system unless the writer chooses one. All colors are named in one place. The author will choose the final colors, which must keep a contrast of 4.5:1 for text.
- The target is WCAG 2.2 level AA. Everything works at 200% zoom and in a window 320 px wide.
- **Calendar:** arrow keys move by day and week, Page Up and Page Down by month, Home and End within the week. Enter opens the day, and Shift selects a range.
- **Shortcuts when not typing:** `N` new entry, `/` search, `T` today, `L` lock, `?` list of shortcuts. They can be turned off.
- Tab leaves the editor. Color is never the only sign of anything. Screen readers announce search results, errors and locking. They announce saving only when it fails. Motion follows the system's setting.

### Language

- UI text is in one JSON file per language, built with Paraglide. A missing message is a build error, and a missing translation shows the English text. v1 ships English only.
- Dates, plurals and the first day of the week follow the browser's language and region, using `Intl`. The layout uses start and end instead of left and right. Each paragraph finds its own direction.
- The Go program sends codes, not sentences. The few texts it shows itself come from the same files.

## Architecture

```text
cmd/deerdairy          starts the app
cmd/deerdairy-speech   the separate speech program
internal/…             the packages below
ui/                    Svelte source and the built files
```

| Package | What callers get | What it hides |
|---|---|---|
| `securestore` | Open with a passphrase or recovery key, read and change records and files in one all-or-nothing step, list damage, change a secret | Ciphers, keys, the protected summary, SQLite, safe write order |
| `journal` | Entries, tags, past versions, Recently deleted, search | Their rules, the in-memory view, the search index, upgrade steps |
| `backup` | Make, list, check, restore, repair | Backup layout, which backups to keep, which files can go |
| `export` | Write an export of a selection | File names, headers, link changes |
| `app` | Start, unlock, lock, quit | The one open journal, the order of starting and stopping, the idle timer, the file lock |
| `web` | An HTTP handler | Sessions, request checks, headers, routes |
| `desktop` | Show the window or open a browser, show the menu, report sleep and screen lock, show an error | Each operating system's own code |
| `speech` | Audio in, text out | The separate program and the model download |
| `settings` | Typed settings with defaults | The file and how it is saved |

- `securestore` knows nothing about entries. Only `securestore` and `backup` touch the journal's files. Only `cmd/deerdairy` depends on `web`. A linter rule in CI enforces this.
- Go interfaces exist only for `desktop` and `speech`, which have several real implementations. Time is passed in. Storage tests use the real storage code in a temporary folder.
- The UI is a single page in Svelte 5 and TypeScript, using Milkdown with `preserveSource` on and image resizing off. It talks to a JSON API on Go's standard router.
- The built UI is committed and embedded, so building the app does not need Node. CI rebuilds it and fails on any difference. macOS builds also need Apple's command line tools, and the speech program needs its C++ engine. Nothing is loaded from the internet.
- UI dependencies are pinned in a lockfile and installed without running their install scripts. A notices file lists third-party licenses.
- The menu bar and tray icon use `fyne.io/systray`.
- Speech uses transcribe.cpp and the Cohere Transcribe 2 Nano model (Apache-2.0, 14 languages). The speech program gets audio and returns text, never sees keys or entries, and stops when idle. The model comes from Deer Dairy's own GitHub releases. Its address, size and SHA-256 are fixed in the source, and it is checked before each use. Speech is not available on Windows on Arm or on Linux without glibc.

### Settings

| Readable, in `settings.json` | Encrypted, in the journal |
|---|---|
| Port | Time until the journal locks |
| UI language and theme | Fonts and text size |
| Backup folder | First day of the week |
| Whether to check for new versions, and when the app last did | Spell checker, shortcuts |
| | Speech to text: on or off, and language |

If `settings.json` is damaged, the app uses defaults for what it cannot read, keeps the old file as `settings.damaged.json`, and says so. Developers can use `--data-dir`, `--log-level` and `--no-browser`, which prints the address instead of opening the window or the browser.

### Logging

- Logs stay in the data folder, in up to three files of 5 MB. Nothing is sent anywhere.
- **INFO:** start, quit, unlock, lock and why, failed unlocks, upgrades, backups, checks, damage, repairs, exports, passphrase and key changes, model downloads.
- **DEBUG:** request route, status and duration, save and index times, desktop events, speech program start and stop. It is off unless `--log-level=debug` is used.
- Logs never contain text, tags, entry dates, search text, file names, chosen folder paths, passphrases or keys. Requests are logged by route pattern. Types that hold content print as "[hidden]". After a crash, the log says where it happened, not with what values. The speech program's own output is discarded.
- Settings can show a problem report with the app version, operating system and recent log lines. It is copied only after the writer has seen it.

## Tests

Most tests are integration tests on a real journal in a temporary folder. All of them run on macOS, Windows and Linux.

**On every change**

- **Nothing readable on disk:** use every feature with recognizable test text, then search the data folder, logs, backups and temporary folder for it.
- **Damage is noticed:** change, remove, swap and roll back every kind of record, group, key slot and attachment.
- **Crashes lose nothing saved:** stop the program at each step of saving, merging tags, adding a file, changing the passphrase, upgrading, backing up and repairing. The journal opens in its old or new state, never in between.
- **Failures are handled:** full disk, no permission, a backup folder that disappears, and damage found together with a waiting upgrade or a forgotten passphrase.
- **Recovery works:** the recovery key opens the journal after a passphrase change, old secrets do not open the current journal, and nothing encrypted with old keys is left in it.
- **Backups can be restored,** including on another operating system.
- **The server refuses strangers:** wrong `Host`, other sites and ports, no session, used and expired tokens, a locked journal.
- **The UI works** in Chromium, Firefox and, except on Windows, WebKit under the real security policy, including pasted HTML with remote images and scripts. Accessibility checks and a test language for untranslated text run too.

**On every release**

- A sample journal from every earlier release is upgraded and compared.
- A short Python program, written only from `docs/format.md`, opens a sample journal.
- The speed limits above hold at full size.
- Installers work on clean Windows and Linux machines: install, start, unlock, quit, uninstall.
- By hand on macOS: the window, second launch, sleep, screen lock, logout, menu bar, VoiceOver, and typing Japanese or Chinese.

## Releases

| Platform | Download | Signing |
|---|---|---|
| macOS 13 or later | One `.dmg` for Intel and Apple silicon | Apple Developer ID and notarization, 99 USD a year |
| Windows | One installer per processor type, without administrator rights (Inno Setup) | None at first, then SignPath Foundation if it accepts the project |
| Linux | `.deb`, `.rpm` and `.tar.gz` | Checksums and attestations |

- The speech program is part of every package and is signed with the app.
- GitHub Actions builds releases from a tag. Each is immutable and comes with `SHA256SUMS` and build attestations. The Go parts for Windows and Linux can be rebuilt identically.
- The app asks GitHub about new versions at most once a week, and only if the writer agreed. It shows a link and never updates itself. This check and the speech model are the only times it uses the internet.
- Uninstalling leaves the journal in place and says where it is.

## Build order

Each step ends with something that works and is tested.

1. **Storage:** `securestore`, `docs/format.md`, the Python reader, and the damage and crash tests.
2. **Opening a journal:** start, setup, passphrase, recovery key, unlock, lock, quit, and the server's checks.
3. **Writing:** entries, the editor, tags, the calendar, past versions and Recently deleted.
4. **Safety:** backups, restore, repair, export and the upgrade mechanism. After this step the author can start using it for real.
5. **Attachments and search.**
6. **Desktop and packages:** menu bar and tray icon, sleep and screen lock, installers, signing.
7. **Speech to text.**
8. **First public release:** outside review of the format and security, accessibility check, documentation.

## To confirm along the way

- **Editor, step 3:** the author has not compared Milkdown with CodeMirror by hand. Firefox, screen readers and Japanese or Chinese input have not been tested. Entries are Markdown, so the editor can still change.
- **Speech, step 7:** test the engine and model with real dictation on the author's Mac and an older Windows laptop. If a one-minute recording takes more than 15 seconds or the text needs heavy correction, use Whisper Small in the same engine.
- **Window, step 6:** a prototype on macOS 27 handled setup, writing, copying and pasting, saving, printing, closing and quitting. Not tried yet: WebView2, the microphone, VoiceOver, Japanese or Chinese input, and macOS 13, whose web engine must send `Sec-Fetch-Site`.
- **Signing, step 6:** the author still has to approve the yearly cost and having a legal name shown on the certificate.
- **Speed:** only one fast Mac has been measured. Check unlocking, including the Argon2id settings, on an older computer in step 1.
- **Security claims:** the app never claims to be audited unless it has been.
