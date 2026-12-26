# Step 1: Storage

## In plain words

This step builds the locked box the journal lives in. You can put things in, take them out, and change the lock. If someone tampers with the box, or the computer dies while you are using it, the box can tell. There is nothing to see yet, only code and tests.

## Goals

- `internal/securestore` keeps records and files encrypted, and hides ciphers, keys, SQLite and the write order from the rest of the app.
- Every save happens completely or not at all.
- Anything changed, missing, swapped or older than it should be is noticed and named.
- A journal can be read by another program written only from `docs/format.md`.

## Before starting

- Read "Security", "Storage and encryption" and "Tests" in the [spec](../docs/spec.md), and [ADR 0001](../docs/adr/0001-journal-files-reveal-counts-and-sizes.md) and [ADR 0002](../docs/adr/0002-changing-a-secret-re-encrypts-the-journal.md).
- Each task is one commit with its tests and its part of `docs/format.md`.
- Groups A to D go in order. E and F can be done side by side. G comes last.

## Decisions made here

- **The caller says whether a save is the writer's own change.** Only those update the time of the last change, so a backup or a clean-up does not look like writing.
- **Some files can be marked as replaceable,** for the thumbnails in step 5. If one is damaged or missing, it is reported separately and the journal stays open for writing.
- **The size of an attachment must be known before it is written,** because every encrypted piece includes the number of pieces. Browsers know a file's size before uploading it.
- **Passphrase rules** (length, common passphrases, the word generator) belong to step 2. The store accepts any passphrase that is not empty.
- **The format can still change freely** until step 4 is finished and a real journal exists. After that, every change needs an upgrade step.

## Tasks

### Group A: Groundwork

1. **Set up the Go module, linter and CI.** Module `github.com/papito/deerdairy`, tests and linter on macOS, Windows and Linux for every push. The linter checks which packages may import which.
   *Done when* a passing and a deliberately failing test behave as expected on all three systems, and a forbidden import fails the build.

### Group B: Keys

2. **Encrypt and decrypt one piece of data.** AES-256-GCM with random nonces. The kind and identifier are authenticated with the data, and separate keys for records and the summary come from the master key through HKDF.
   *Done when* a piece opens only with the right key, kind and identifier, and any changed byte is refused.
3. **Turn a passphrase into a key.** Unicode NFC, then Argon2id with 256 MiB, 3 passes and 4 threads. Settings below that or above a safe limit are refused.
   *Done when* the same passphrase typed in different Unicode forms gives the same key, and settings outside the limits return an error without allocating the memory.
4. **Make a recovery key and lock the master key with it.** 28 characters in seven groups, with a 12-bit check. HPKE with ML-KEM-768 and X25519 locks the master key using only the public half.
   *Done when* a typo is reported as a typo, a wrong but valid key as a wrong key, and the public half cannot unlock anything.

### Group C: Records

5. **Create and open a journal.** The database, both copies of the key slots, the SQLite settings and owner-only permissions. A journal can be created with or without a recovery key, and opened with either secret.
   *Done when* a journal can be closed and opened again with each secret, a wrong one is refused, and a journal with a newer format version is refused before the passphrase is needed.
6. **Save and read records with the protected summary.** One call makes any number of changes, and either all or none are kept. Each record has a short encrypted description for damage reports. Encrypted data is decrypted and compared before it is written.
   *Done when* changes from one call appear together after reopening, and a failed call leaves no trace.
7. **Survive being stopped during a save.** A test starts a second process, stops it at each step of a save, and opens the journal again. Other tests fill the disk and take away permission to write.
   *Done when* the journal always opens in its old or new state on all three systems, and a failed save says why. This does not imitate a power cut, which depends on SQLite's own guarantees and the settings from task 5.

### Group D: Damage

8. **Report damage and open for reading only.** Opening checks every record and returns a list of what is changed, missing, swapped or older, with descriptions. A damaged journal refuses changes.
   *Done when* one table of tests covers every kind of damage to records, groups, `top` and key slots, and each is reported by name.
9. **Repair key slots and the summary.** A damaged key slot is restored from its copy. A damaged summary can be rebuilt from the key slots and the records that pass their own check, and the result says that missing or older items cannot be ruled out.
   *Done when* a journal opens with either key slot copy damaged, and opens for writing again after its summary is rebuilt.
10. **Replace or drop damaged items.** One call puts back given content for damaged or missing records and files, or drops them. The caller decides which. Step 4 uses this for repairs.
    *Done when* the journal opens for writing once no damage is left, untouched items are identical, and stopping the program halfway leaves the damage as it was.

### Group E: Attachments

11. **Add and read attachments.** Each file has a random name and its own key, and is encrypted in 1 MiB pieces as it arrives. It is flushed and renamed before the record that points to it is saved.
    *Done when* a 500 MB file goes in and comes out unchanged without being held in memory, and a file whose size differs from the announced one is refused.
12. **Remove attachments and clean up.** The record goes first, then the file. A separate call removes files nothing refers to. The caller decides when that is allowed.
    *Done when* stopping the program at each step leaves at most an unused file, and clean-up removes it but never a file in use.
13. **Check attachments.** Opening confirms that each file exists with the right size. A full check reads every piece, and can be stopped and continued. Replaceable files are reported separately.
    *Done when* a missing, shortened, changed or swapped file is reported with its description, and a missing replaceable file does not stop writing.

### Group F: Changing secrets

14. **Change the passphrase.** A new master key, and every record re-encrypted in one transaction, without holding all of them in memory. The recovery key keeps working.
    *Done when* the old passphrase no longer opens the journal, the recovery key does, and stopping the program at any step leaves either the old or the new passphrase working. The recovery key also still works when the summary was rebuilt before the change.
15. **Add, replace and remove the recovery key.** All three need the current passphrase. Opening with the recovery key allows setting a new passphrase, unless the journal is damaged.
    *Done when* a replaced or removed key no longer opens the current journal, and a damaged journal can still be read with the recovery key.
16. **Open an older copy of the journal.** The journal keeps the keys of its older copies in an encrypted record, for as long as the caller wants. A copy can be opened with such a key, for reading only.
    *Done when* copies made before each of two passphrase changes can be read through the current journal, but not with its current passphrase.

### Group G: Proof

17. **Read a journal without the app.** A sample journal in the repository, and a short Python program written only from `docs/format.md`. Both run in CI.
    *Done when* the Python program prints every record and attachment of the sample with either secret.
18. **Check for leaks and measure at full size.** One test stores recognizable text everywhere and searches every file for it. Later steps add their features to it. Another runs with 50,000 entries and 10,000 past versions, and the same measurement can be started from the command line.
    *Done when* nothing readable is found, checking all records takes under 3 s, and a save takes under 100 ms.

## By hand

- Run the measurement from task 18 on an older computer. If turning the passphrase into a key takes much longer than 2 seconds there, ask the author about lower Argon2id settings. They would have to change in the spec, the code's fixed minimum, `docs/format.md` and the sample journal.

## Not in this step

Entries, tags and their rules (step 3), backups and repair from them (step 4), and any screen.
