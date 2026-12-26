# Step 5: Attachments and search

## In plain words

This step adds two things a growing journal needs. You can add photos and other files to what you write, and you can find something you wrote years ago by typing a few letters of it.

## Goals

- Files of any type can be attached, and nothing about them is readable on disk.
- Images appear in the entry. Risky files can only be saved, never opened inside the app.
- Search shows results while typing, even with 50,000 entries, and leaves nothing on disk.

## Before starting

- Step 4 is finished. A real journal may already exist, so any change to the stored structure needs an upgrade step.
- Read "Using the journal", "Storage and encryption" (above all "Attachments", "Writing safely" and "In memory"), "Backups and damage", "Local server" and "Tests" in the [spec](../docs/spec.md).
- Each task is one commit with its tests. Tasks that are only about screens do not need tests written first.
- Every task logs the events the spec lists for what it builds, and adds its feature to the test from step 1 that searches the disk for readable text.
- Groups A and B go in order. C can start once task 1 is done. D comes last.

## Decisions made here

- **A thumbnail is its own encrypted file,** like an attachment. Kept as a record, every backup would copy it again.
- **A damaged or missing thumbnail is not journal damage.** It uses the replaceable files from step 1, and the page makes a new one from the original.
- **Search text is sent in the request body,** never in the address, so it cannot end up in the browser's history.

## Tasks

### Group A: Attachments in the journal

1. **Attach files to entries.** Entries and past versions list their attachments, and several entries can share one. A file is deleted when nothing uses it, except while the journal is damaged.
   *Done when* a photo removed from an entry comes back with its past version, and a shared file stays until its last use is gone.
2. **Accept uploads.** Up to 500 MB, encrypted as they arrive, never collected in a temporary file. The type is decided from the content.
   *Done when* a large upload uses little memory, a stopped one leaves nothing behind after the next start, and a file with a false extension is not treated as an image.
3. **Serve files safely.** Images from `/files/<random>`, made for one session and useless after locking. Saving always sends a download, with a sandbox policy.
   *Done when* an HTML or SVG file cannot run in the app in any of the three browsers, and an old address stops working after locking.
4. **Store thumbnails.** Made by the page, sent with the image or later, stored as replaceable files, served like images, and removed with their original.
   *Done when* deleting a thumbnail's file leaves the journal open for writing, and the thumbnail is made again the next time it is needed.

5. **Back up and restore attachments.** Every attachment and thumbnail is copied to the backup folder once and read back. A readable list beside each backup names the files it uses, and files that no backup needs are removed. In the copy of the journal that is set aside before continuing without damaged items, the files are hard links, or real copies where the disk does not support links.
   *Done when* a second backup copies no attachment again, stopping the program never leaves a backup that looks complete but lacks a file, and a photo deleted for good comes back when an older backup is restored.
6. **Check attachments in the background.** Once a month, read in full the journal's attachments and their copies in the backup folder. "Check journal now" reads those of the journal at once.
   *Done when* the check continues after locking and unlocking, and never slows down writing noticeably.

### Group B: Attachments on screen

7. **Add files to an entry.** By button, by dropping, and by pasting an image. Shows progress, and explains a file that is too large.
   *Done when* leaving the entry during an upload either finishes it or says that it stopped.
8. **Show images.** In the text or below it, at most 70% of the window's height, larger when clicked, with an optional description. Lists use thumbnails.
   *Done when* a day with 100 photos opens quickly, and HEIC shows as a card where the browser cannot display it.
9. **Show other files as cards.** Name, type, size and Save, with a note that the saved copy is not encrypted.
   *Done when* a file saved this way is identical to the original.
10. **Include attachments in exports.** Original names, numbers for duplicates, changed links, and a warning about locations in photos.
    *Done when* the exported Markdown shows its images in an ordinary Markdown viewer.

### Group C: Search

11. **Build the index in memory.** Words as written and their basic forms, pairs of characters for Chinese and Japanese, attachment names. Built in the background after unlocking and updated with every save.
    *Done when* writing works while the index is being built, and locking stops the building.
12. **Answer searches.** Every word must match, and the last one also matches the beginning of a longer word. Quotes find exact phrases. Searches can be combined with tags and dates. Past versions and deleted entries are never found.
    *Done when* one table of tests covers half-typed words such as "runn", accents, phrases, Chinese and Japanese, and odd punctuation.
13. **Show results while typing.** The search field and its `/` shortcut, highlighted words, newest first, tags offered as filters, and how many entries were found. Says so while the index is not ready.
    *Done when* results of an older search never replace newer ones, and a screen reader hears the count once typing stops.
14. **Export a date range or the current results.** Two more choices on the export screen.
    *Done when* the export contains exactly the chosen entries.

### Group D: At full size

15. **Test leaks and speed with everything in use.** 50,000 entries, thousands of attachments, all features with recognizable text.
    *Done when* a search takes under 200 ms, checking all records still takes under 3 s, and nothing readable is found on disk.

## Not in this step

Playing video and audio, which v1 does not do.
