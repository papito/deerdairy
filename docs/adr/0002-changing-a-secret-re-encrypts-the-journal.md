# Changing the passphrase or recovery key re-encrypts the journal

The passphrase and the recovery key each unlock one random master key, which encrypts every record. Changing either one creates a new master key and re-encrypts all records in one transaction. Otherwise, someone with an old copy of the journal and the old passphrase could recover the master key and read every later copy.

## Considered Options

- **Rewrite only the locked master key,** as restic does: instant, but it leaves the weakness above. Re-encrypting 60,000 records took 2.5 seconds on an Apple M5 Pro, so the safer choice costs little.

## Consequences

- The recovery key is usually on paper when the passphrase changes. The journal therefore keeps a public key made from it, which can lock the new master key but not unlock it.
- A damaged journal has to be repaired before its passphrase can be changed, because a damaged record cannot be re-encrypted.
- Attachments have their own keys, stored in encrypted records, so they are not rewritten.
- Older copies and backups still open with the old passphrase or recovery key. The journal keeps the keys of its own older backups, encrypted, so that it can still repair itself from them.
