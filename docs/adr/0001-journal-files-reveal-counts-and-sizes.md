# Journal files may reveal counts and sizes, but never content

Without the passphrase, a journal's files show roughly how many entries and attachments there are, their approximate sizes and when they changed. Everything else about them is encrypted, including entry dates, tags, and attachment names and types. We accept this because it reveals how often someone writes, not what they write, and it lets us encrypt each record with a standard cipher that detects tampering.

## Considered Options

- **Encrypt the whole database file:** hides the number and size of entries. No established option that works without C code promises to detect tampering, and the mature ones that do promise it need C code. Attachments would still need padding or packing to hide their sizes.

## Consequences

- Encrypting records separately does not let the app detect that one is missing or was replaced with an older version. The journal therefore needs a protected summary of all its records, updated with every save.
- Replacing the whole journal with an older, genuine copy cannot be detected, because it looks the same as restoring a backup.
