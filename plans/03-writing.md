# Step 3: Writing

## In plain words

This is where the app becomes a journal. You can write, and your words are saved as you type. You can put tags on entries, look around in the calendar, and get back what you deleted or changed.

## Goals

- Entries, tags, past versions and Recently deleted follow the rules in the spec.
- Writing feels calm, and at most about five seconds of typing can ever be lost.
- The sidebar, calendar and lists look and work as the author chose.

## Before starting

- Step 2 is finished.
- **By hand, before group C:** the author compares Milkdown and CodeMirror by writing a real entry in both. Switch to the branch `prototype/editors` and run `node prototypes/editors/serve.mjs`. If CodeMirror feels better, group C changes. CodeMirror also adds its own styles, so the security policy in the spec would need a small exception.
- Read "Using the journal", "What the browser may keep", "User interface" and "Tests" in the [spec](../docs/spec.md).
- Each task is one commit with its tests. Tasks that are only about screens do not need tests written first.
- Every task logs the events the spec lists for what it builds, and adds its feature to the test from step 1 that searches the disk for readable text.
- All groups go in order. The editor comes before the main screen, because the list of a day's entries uses it.

## Decisions made here

- **Entries and past versions store a list of attachments from the start,** although it stays empty until step 5. The structure of a journal then does not change after the author starts using it.
- **A save carries the version it is based on.** This is how the app notices an out-of-date tab.
- **The time is passed in,** so tests can move through the 30 days.
- **Lists show entries with the same editor, set to read-only.** An entry then looks the same everywhere, and there is no second way of displaying Markdown to keep safe.

## Tasks

### Group A: Entries

1. **Create and change entries.** Text, entry date, created and last edited with time zone, the Markdown dialect, and the first line shown in lists. An empty entry is never saved.
   *Done when* entries survive locking, a day keeps its order, and changing the computer's time zone does not move an entry to another day.
2. **Keep past versions.** One per editing session, with text, tags and attachments. Restore one, or clear them. Versions older than 30 days are removed at unlock.
   *Done when* a session with many saves creates one past version, and a session without changes creates none.
3. **Delete and restore entries.** Recently deleted, emptying an entry, deleting for good with its past versions, and removing items older than 30 days at unlock.
   *Done when* each rule about entries in "Deleting" has a test, and nothing is removed before 30 days. Rules about tags come with task 6, and backups in step 4.
4. **Keep text from an out-of-date tab.** A save based on an older version is refused. If the journal locks first, the text becomes a past version, or a new entry if the original is gone.
   *Done when* two tabs editing one entry never overwrite each other, and no text is lost by locking.

### Group B: Tags and looking around

5. **Create, change and use tags.** Unique names ignoring capitals, 12 colors, one emoji. Adding or removing a tag counts as editing the entry; renaming one does not.
   *Done when* a rename shows everywhere at once, including past versions and Recently deleted.
6. **Merge, delete and restore tags.** All the cases in the spec, each in one transaction.
   *Done when* one table of tests covers merging, entries with nothing but the tag, restoring entries of a deleted tag, and names that are in use again. Stopping the program during a merge changes nothing or everything.
7. **Answer questions about days quickly.** An in-memory view for a day, a date range, a month and tag counts, updated with every save.
   *Done when* each answer takes under 50 ms with 50,000 entries.
8. **Offer all of this to the UI.** Routes for entries, tags, days, ranges and Recently deleted, available only to an unlocked session.
   *Done when* a locked session is refused on every route, checked by a test that lists the routes.

### Group C: The editor

9. **Add the editor.** On a plain page until the main screen exists. Milkdown with `preserveSource`, only the formatting in the spec, the chosen sizes and headings, Tab leaving the editor, and a toolbar.
   *Done when* a set of awkward Markdown samples comes back unchanged after opening, and after editing another paragraph.
10. **Clean up what is pasted.** Remote images are dropped, and links other than `https`, `http` and `mailto` become plain text, before anything is stored.
    *Done when* pasted scripts, tracking images and `javascript:` links never reach the stored text.
11. **Save while writing.** One second after a pause, every five seconds while typing, when the page is hidden and before locking. A full disk and an out-of-date tab are explained, with a way to copy the text.
    *Done when* stopping the browser or the app while typing loses at most about five seconds.
12. **Edit the date and tags of an entry.** Typing a new name creates the tag. An entry shows when it was written if that was another day.
    *Done when* an entry can be written, dated and tagged by keyboard alone, and no field that holds content is remembered by the browser.

### Group D: The main screen

13. **Build the sidebar and the right side.** New entry, Today, Date range, the tag list with counts, and Back. Below 760 px the sidebar is a drawer. Entry dates and text never appear in the address or title.
    *Done when* everything works at 320 px wide and at 200% zoom.
14. **Build the calendar.** Emoji or colored dots, "+" when they do not fit, all names on hover and focus, arrow keys, Page Up and Page Down, Home and End, Enter, and Shift for a range. The first day of the week follows the region.
    *Done when* it can be used by keyboard alone, and a screen reader gets each day's entries and tags.
15. **List a day and a date range.** Entries in full for a day, lists for a range, and filtering by a tag from the sidebar.
    *Done when* a range with thousands of entries scrolls smoothly.
16. **Manage tags.** Rename, color, emoji, merge and delete, saying first how many entries are affected.
    *Done when* color is never the only difference a person can see.

### Group E: Looking back and settings

17. **Show past versions and Recently deleted.** View, restore, clear and delete for good, showing how long each item stays.
    *Done when* every restore tells the writer about anything unexpected, such as a tag that returns everywhere.
18. **Add shortcuts.** `N`, `T`, `L` and `?`, which can be turned off. `/` comes with search in step 5.
    *Done when* shortcuts never fire while typing.
19. **Add writing settings.** Theme, fonts, text size, first day of the week, and the spell checker with its warning.
    *Done when* each applies at once and is still there after unlocking again.

## By hand

- Write in it for a few days with made-up entries. Try the editor in Firefox, with VoiceOver, and with Japanese or Chinese input.

## Not in this step

Attachments and search (step 5). The search field appears with search. Do not keep a real journal yet: there are no backups until step 4.
