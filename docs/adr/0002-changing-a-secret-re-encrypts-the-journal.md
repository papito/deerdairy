# Changing the passphrase or recovery key re-encrypts the journal

The passphrase and the recovery key each unlock one random master key, which encrypts every record. Changing either one creates a new master key and re-encrypts all records in one transaction. Otherwise, someone with an old copy of the journal and the old passphrase could recover the master key and read every later copy.

## Considered Options

- **Rewrite only the locked master key,** as restic does: instant, but it leaves the weakness above. Re-encrypting 60,000 records took 2.5 seconds on an Apple M5 Pro, so the safer choice costs little.
- **Write the re-encrypted journal to a new file** and replace the old one with it: needs as much disk space as the chosen way, and Windows can refuse to replace a file that another program, such as a virus scanner, has open.

## Consequences

- When SQLite moves rows, it leaves copies of them in unused space inside its pages. With `secure_delete`, it clears that space only when a whole table is emptied or dropped. The records therefore move to a new table, so that nothing encrypted with the old keys stays in the file.
- During the change, the disk needs free space for a second copy of the database.
- The recovery key is usually on paper when the passphrase changes. The journal therefore keeps a public key made from it, which can lock the new master key but not unlock it.
- A damaged journal has to be repaired before its passphrase can be changed, because a damaged record cannot be re-encrypted.
- Attachments have their own keys, stored in encrypted records, so they are not rewritten.
- Older copies and backups still open with the old passphrase or recovery key, and only with that. The journal does not keep the old keys, because nothing needs them: a backup is always restored as a whole, with the secret from that time.
