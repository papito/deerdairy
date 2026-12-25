# Entries are stored as Markdown

The text of an entry is CommonMark with strikethrough and task lists, and each entry records that dialect. A journal should stay readable for decades, with or without Deer Dairy, and Markdown is readable without any software. It also lets the editor be replaced without converting old entries.

## Considered Options

- **The editor's own JSON:** nothing is lost between editor and storage, but every entry would depend on that editor.
- **HTML:** allows underline, color and alignment, but it can carry scripts and is hard to read as plain text.

## Consequences

- There is no underline, text color, font size or alignment.
- An editor that hides the Markdown symbols must keep text it does not understand unchanged, and must never rewrite an entry that was only opened.
