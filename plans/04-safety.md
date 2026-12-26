# Step 4: Safety

## In plain words

This step protects the journal from being lost. It keeps checked copies somewhere else, and can put one back when something breaks. It can also hand you everything as ordinary files. When it is done, you can start keeping your real journal.

## Goals

- Backups happen without the writer having to think about them, and each one is known to work.
- Damage never keeps the writer from reading what is intact, and there is always a way to write again.
- The journal can leave the app as plain files at any time.
- The stored format is fixed, so that a real journal can be started.

## Before starting

- Step 3 is finished.
- Read "Export", "Recovery key", "Writing safely", "Lock", "Upgrades", "Backups and damage" and "Tests" in the [spec](../docs/spec.md).
- Each task is one commit with its tests. Tasks that are only about screens do not need tests written first.
- Every task logs the events the spec lists for what it builds, and adds its feature to the test from step 1 that searches the disk for readable text.
- Groups A to C go in order. D can be done alongside them. E needs groups A and B. F comes last.
- Lock, sleep and Quit can stop every job in this step. Each job's task tests that this leaves nothing half finished.

## Decisions made here

- **There is one way to recover: restoring a whole backup.** Taking single items from backups would need the keys of old backups, a way to compare versions, and more screens. That is too much for something that rarely happens. The writer can still copy a damaged entry from a restored backup by hand.
- **Backup folder layout:** `Deer Dairy backups/<journal identifier>/`, with one database per backup named by date and time. Two journals can then share a drive.
- **The database is copied through SQLite,** not as a file, so a backup can be made while the journal is in use.
- **A backup counts only after it has been read back.** Until then it has a temporary name.
- **The folder is the only record of which backups exist.** If two copies of one journal back up to the same folder, for example after a restore on a second computer, the usual rules apply to all of their backups together.
- **The writer pastes the path of a folder.** The system's own dialog comes with `desktop` in step 6.
- **There are no upgrade steps yet.** Upgrades run in the newer version of the app, so this version only has to refuse a journal that is newer than itself.

## Tasks

### Group A: Backups

1. **Make and check a backup.** Copy the database, read back what was written, then give the backup its final name. Refuse while the journal is damaged.
   *Done when* a backup made during writing opens with its passphrase, and stopping the program never leaves a backup that looks complete but is not.
2. **Keep the right backups.** 7 daily, 4 weekly and 3 monthly.
   *Done when* a test that moves through a year keeps the right ones, and another journal's backups are never touched.
3. **Back up at the right time.** After unlocking when the last one is over a day old and the writer has changed something since, and when asked. One warning when the last good backup is over a week old and the writer has changed something since.
   *Done when* an unplugged drive never blocks writing and leads to the warning, and days without writing add no backups.
4. **Show backups in setup and settings.** Paste a folder's path or decide later, back up now, see the last good backup, and a reminder when backups stay on the same computer.
   *Done when* the writer can always see when the last good backup was made, and a folder that is missing or cannot be written to is explained.

### Group B: Restoring

5. **Restore a backup.** From setup and from the unlock screen. Name a folder, pick a date, enter the secret from that time, check first, and set an existing journal aside.
   *Done when* a backup made on one system restores on each of the others in CI, a failed restore leaves the existing journal in place, and a locked session cannot see any file name except those of backups.

### Group C: Damage

6. **Get a damaged journal working again.** List what is affected, then offer to restore a backup or to continue without the damaged items. Before continuing, set aside a copy of the journal. If the protected summary is damaged, rebuild it and show the warning.
   *Done when* every damaged journal that still opens can be made writable again, undamaged items never change, and the writer can switch back to the copy. The recovery key followed by a new passphrase works on a journal that was damaged. Stopping the program leaves the old or the new state. If the journal cannot be opened at all, for example because both key slots are damaged, the unlock screen offers to restore a backup.

### Group D: Export

7. **Export the journal.** One Markdown file per entry in a folder per year, with a header and safe names, and a README. The folder has a temporary name until it is complete. The screen shows the warnings and what is left out.
   *Done when* names that Windows refuses are adjusted, an existing folder is never replaced, and the entries and tags read back from the files match the journal. An export of a full-size journal finishes, can be stopped, and does not cause a lock.

### Group E: Forgetting for good

8. **Remove deleted items from backups too.** Make a new backup, then delete the older ones and all copies of this journal that were set aside. Offered when deleting for good and after a passphrase or key change. The app first says how many backups and how many copies will be deleted.
   *Done when* text deleted this way is not in any remaining backup or copy of this journal, other journals that were set aside are kept, and nothing is deleted if the new backup fails.

### Group F: Ready for real use

9. **Freeze the format.** First make sure that the test for readable text on disk covers everything built so far. Then make three changes, in this order:
   - Stop keeping the keys of older copies. Remove them from `securestore`, `docs/format.md`, ADR 0002, the Python reader and the sample journal. A journal still opens copies made with its current key, which is how a new backup is checked.
   - Refuse a journal with a newer content version after unlocking. Only the format version is checked so far.
   - Keep a sample journal from this commit and a list of every stored field, tied to the content version. State in `docs/format.md` that changes now need an upgrade step.

   *Done when* a journal with a newer content version is refused without changes, and adding, renaming or removing a stored field without a new content version fails a test.

## By hand

- Back up to an external drive, restore on another computer, and unplug the drive during a backup.
- Then the author can start a real journal.

## Not in this step

Attachments in backups and exports, and exporting a date range or search results (step 5). The system's folder dialog (step 6). The problem report (step 8). Upgrade steps, which are built with the first change that needs one.
