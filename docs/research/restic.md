# What Deer Dairy can take from restic

Research for [#4](https://github.com/papito/deerdairy/issues/4). It feeds [#14](https://github.com/papito/deerdairy/issues/14) (storage and encryption design), [#15](https://github.com/papito/deerdairy/issues/15) (ciphers and keys) and [#19](https://github.com/papito/deerdairy/issues/19) (backup, integrity checks and restore).

Source: restic at commit [`c1812b9`](https://github.com/restic/restic/tree/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca) (24 December 2026, after v0.20.0). The code was read, not run. "Inference" marks a conclusion of ours that the source does not state. restic says "password"; this document says Passphrase for both programs.

## Short answer

- **Copy restic's boundaries.** Its storage backends handle only named files of encrypted bytes. All encryption, checking and structure sits one layer above, and a linter rule enforces the split.
- **Copy its key design.** A random master key encrypts the data, and the Passphrase only unlocks that key. Changing the Passphrase rewrites one small file.
- **Do not copy its storage format for the live Journal.** restic never edits a stored file. Each save would add several new ones, and deleted text would remain until a separate cleanup ran. The Journal needs a store that can update in place, in transactions.
- **Do use the write-once approach for backups and probably attachments**, which do not change once written.
- **Checks must do two things restic's do not:** notice a missing or outdated backup, and check every key file.
- **Do not build on restic itself.** Its Go packages cannot be imported, by design. Running the program would add a 12–14 MB download per platform and a second set of keys. People can still use restic to copy Deer Dairy's backup files elsewhere.

## Recommendations

### Storage (#14)

| Idea in restic | Verdict | Why |
|---|---|---|
| Storage layer sees only encrypted bytes | Borrow | Storage bugs cannot leak text, and storage can be swapped or faked in tests. |
| Linter rule that blocks imports across layers | Borrow | A few lines of configuration keep the boundary intact. |
| One test suite that every backend must pass | Borrow | An in-memory store used in tests then behaves like the real one. |
| The 13-method backend interface | Adapt | Save, load, list, remove and stat are enough. The rest serves cloud storage. |
| Temporary file, flush, rename, flush folder | Borrow | Safe way to write any standalone file: backups, attachments, key file. |
| Decrypt and compare before storing | Borrow | Catches memory faults and bugs while the original is still available. |
| Write data first, and the record that points to it last | Borrow | A crash leaves unused data, never a broken reference. Matters if attachments are separate files. |
| Files named by the hash of their encrypted content | Adapt | Good for backups and attachments. Never name a file by the hash of its plaintext: that would let someone test whether you have a known file. |
| Packs, index files and chunking | Skip | They solve large-scale deduplication. A Journal is small, and edits would leave waste behind. |
| Lock files with timestamps | Skip | Built for many computers sharing one repository. One local process can use an operating system lock, which a crash releases. |

### Ciphers and keys (#15)

| Idea in restic | Verdict | Why |
|---|---|---|
| Random master key, unlocked by the Passphrase | Borrow | A Passphrase change is quick and never touches the data itself. |
| Key settings stored beside the wrapped key | Borrow | Settings can be strengthened later without breaking old files. |
| Add new key, test it, then remove the old one | Borrow | At every step, at least one key opens the Journal. |
| Several key files for one master key | Adapt | v1 has one Passphrase, but the format should allow a second slot, for example for a recovery code. |
| scrypt, tuned to the computer | Adapt | Prefer Argon2id with a fixed minimum. restic's tuning tops out near 32 MiB and has no floor. |
| Hand-assembled AES-CTR with Poly1305-AES | Skip | Use a standard authenticated cipher that also protects context, such as record ID and version. |
| Username and computer name in clear text in the key file | Skip | Reveals who owns the Journal and gains nothing. |

### Backup, checks and restore (#19)

| Idea in restic | Verdict | Why |
|---|---|---|
| Quick check and full check as separate levels | Adapt | A Journal is small enough to make the full check normal, and to run it on each new backup. |
| Verify on every read, not only during a check | Borrow | Damaged data is reported as soon as it is read, and is never shown as text. |
| Repair keeps a copy first and offers a dry run | Borrow | Repair can lose data, so it must be reversible. |
| Repair by dropping whatever is damaged | Adapt | Restore a healthy backup first; salvage only if there is none. |
| Explicit format upgrade after a passing check | Adapt | Keep the check. Also make a backup, and make the version readable before unlocking. |

## Using restic itself

**As a Go library: no.** Nearly all the code is under `internal/`, which Go refuses to let other programs import. The project says this was ["done on purpose"](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/doc.go#L5-L10), because restic is "a command-line program and not a library". The maintainers have held that position for years:

- 2017: ["restic is not a library, and the only interface we have is the binary"](https://github.com/restic/restic/issues/1089#issuecomment-313778614).
- 2017: they worry that outside code could [skip a lock and damage a repository](https://github.com/restic/restic/issues/404#issuecomment-320488189).
- 2023: exposing the internals would need ["a massive refactoring"](https://github.com/restic/restic/issues/4406#issuecomment-1636406201), and calling the program would be [easier and more maintainable](https://github.com/restic/restic/issues/4406#issuecomment-1646636383).
- 2024: a maintainer asked whether people would want an [explicitly unstable library](https://github.com/restic/restic/issues/4406#issuecomment-2002575409). The request, [#4406](https://github.com/restic/restic/issues/4406), is still open.

Copying parts of the code is legally possible. restic uses the [BSD 2-Clause License](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/LICENSE), which the FSF lists as [compatible with the GPL](https://www.gnu.org/licenses/license-list.html#FreeBSD). The copied code would then be ours to maintain.

**As a bundled program: possible, but skip it for v1.** restic is meant to be scripted. It has [documented exit codes](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/doc/075_scripting.rst#L146-L176) and JSON output that is ["intended to remain backwards compatible"](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/doc/075_scripting.rst#L191-L194). The costs:

- The v0.20.0 downloads for the three desktop systems are [12–14 MB compressed](https://github.com/restic/restic/releases/tag/v0.20.0), one per platform and processor.
- A restic repository has its own master key and Passphrase. Deer Dairy would have to pass a secret to another process through a [file, command or environment variable](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/internal/global/global.go#L186-L212).
- Restoring a Journal would depend on a second program that is still [before 1.0 and may make breaking changes](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/doc/090_participating.rst#L307-L321).

**As the user's own tool: support it.** If each Deer Dairy backup is one finished, encrypted file in a folder the user chooses, then restic or any other tool can copy it elsewhere. Two cautions, both inference:

- Point the tool at the backup folder, not the live Journal. restic reads files one after another, and its only built-in way to freeze them is [Windows-only](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/doc/040_backup.rst#L69-L73).
- A backup that is fully re-encrypted each time looks entirely new, so restic cannot deduplicate it.

## Evidence

### Layers and the backend interface

A [backend](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/internal/backend/backend.go#L19-L90) can save, load, stat, list and remove files. Its other methods cover errors, content hashes, properties, shutdown, wiping, and warming up cold cloud storage. A file is identified by a [type, a name and a "metadata" flag](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/internal/backend/file.go#L13-L49).

The backend is never given the Passphrase, the master key, any plaintext, or the hashes of plaintext. It does see file types, encrypted sizes, timing and which byte ranges are read. It also stores key files, whose [descriptive fields are in clear text](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/internal/repository/key.go#L29-L46).

[Linter rules](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/.golangci.yml#L29-L69) stop backends from importing restic's core types, and stop most other packages from importing backends or the repository's internals, which include the encryption code. Callers above the repository can [write and delete only snapshots](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/internal/restic/filetype.go#L38-L53) directly.

Retries, logging and connection limits are [wrappers with the same interface](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/internal/global/global.go#L591-L624), so backends stay simple. A [shared test suite](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/internal/backend/test/doc.go#L1-L11) runs against each backend, and an [in-memory backend](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/internal/backend/doc.go#L1-L4) exists for tests.

### Repository layout, packs and index

A repository is a [`config` file and folders](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/doc/design.rst#L86-L117) for data, index, keys, locks and snapshots. Except for `config`, files are named by the SHA-256 hash of their stored bytes, and are [written once and never modified](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/doc/design.rst#L31-L48).

- **Blobs** are pieces of files, or directory listings. Each is encrypted separately and identified by the hash of its plaintext.
- **Packs** hold many blobs, with an [encrypted list of contents at the end](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/doc/design.rst#L160-L181). The [target size is 16 MiB](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/internal/repository/repository.go#L28-L30).
- **Index files** record which pack holds each blob. They can be [rebuilt from the packs](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/doc/design.rst#L220-L223).

Plaintext hashes appear only inside encrypted data.

### Ciphers, keys and Passphrase changes

Data is encrypted with AES-256 in counter mode and authenticated with Poly1305-AES, using a [random 16-byte nonce each time](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/doc/design.rst#L315-L326). restic [assembles this itself](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/internal/repository/crypto/crypto.go#L243-L323), which has two drawbacks for a new project:

- It uses Go's standalone `poly1305` package, which its authors have [deprecated as unsafe for general use](https://github.com/golang/crypto/blob/e3d827ec689428c63f8691979ac3058a4b1a4cb9/poly1305/poly1305_compat.go#L19-L23).
- It [does not support additional data](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/internal/repository/crypto/crypto.go#L248-L250), so the cipher cannot tell a valid record from a valid record in the wrong place. restic relies on content hashes for that. Records that change in place have no such hash, so Deer Dairy must bind the record ID and version into the encryption (inference).

One ready-made option is XChaCha20-Poly1305, which Go's documentation [recommends when nonces are random](https://github.com/golang/crypto/blob/e3d827ec689428c63f8691979ac3058a4b1a4cb9/chacha20poly1305/xchacha20poly1305.go#L18-L23).

**Key files.** Each one holds the master key, encrypted with a key that scrypt derives from the Passphrase, plus the [scrypt settings, a salt, the username, the computer name and the creation date](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/internal/repository/key.go#L208-L288). There is one key file per Passphrase. When opening, restic [tries up to 20](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/internal/global/global.go#L301).

**scrypt settings.** restic aims for [500 ms and at most 60 MiB](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/internal/repository/key.go#L55-L61). The memory setting must be a power of two in the [tuning code](https://github.com/elithrar/simple-scrypt/blob/3b9f1a22960983f7009dbaa6efa0d39f953af8be/scrypt.go#L227-L316), so by our calculation it stops at 32 MiB. It goes lower on a slow computer. For comparison, the Argon2 standard's [first recommended option](https://www.rfc-editor.org/rfc/rfc9106.html#section-4) uses 2 GiB, and its second, for computers with little memory, uses 64 MiB.

**Changing the Passphrase** [adds a new key file, opens the repository with it, then deletes the old one](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/cmd/restic/cmd_key_passwd.go#L69-L94). restic also [refuses to delete the key in use](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/internal/repository/key.go#L290-L297). The master key stays the same, with two consequences:

- Anyone who has already obtained the master key keeps access. The only remedy is to [copy everything into a new repository](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/doc/design.rst#L823-L831).
- An older copy of the repository still opens with the old Passphrase (inference). The same would hold for old Journal backups.

**One weak spot.** While trying key files, restic skips those the Passphrase does not fit, but [stops at any other error](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/internal/repository/key.go#L150-L167). From reading the code, one damaged key file could therefore block a good one, unless the user names the right key. We did not test this.

### Format version and upgrades

The version number is [inside the encrypted `config` file](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/internal/restic/config.go#L15-L27), and an unknown version is [refused](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/internal/restic/config.go#L76-L78). An outdated program can therefore say "too new" only after the Passphrase is entered.

Upgrades [must be started by the user](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/doc/045_working_with_repos.rst#L630-L650), because older programs can no longer open the result. The one existing upgrade, from version 1 to 2:

1. [Runs a check first](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/cmd/restic/cmd_migrate.go#L104-L116) and stops if it fails.
2. [Saves a copy of `config`, replaces it, and puts the old one back on failure](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/internal/repository/upgrade_repo.go#L56-L106).
3. Leaves existing data alone. Version 2 can read old and new records side by side, because [each record states its own encoding](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/doc/design.rst#L236-L247).

Step 3 is worth copying: an upgrade that changes one small file is far safer than one that rewrites everything.

### Crash safety and locking

**Single files.** The local backend [writes a temporary file, flushes it, renames it, flushes the folder, and marks the file read-only](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/internal/backend/local/local.go#L108-L201). On macOS, Go uses a [stronger flush, because the normal one may not reach the disk](https://github.com/golang/go/blob/4e8c85f5319d999bfd7617fdc191631e5634e3c5/src/internal/poll/fd_fsync_darwin.go#L13-L33). On Windows, the folder flush is [not possible and is skipped](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/internal/backend/local/local_windows.go#L9-L10).

**Groups of files.** restic has no transactions. It relies on order: [packs, then index, then snapshot](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/doc/design.rst#L646-L694), and the reverse when deleting. An interruption leaves unused files but no broken snapshot.

**Before each write**, restic [decrypts what it just encrypted and compares it](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/internal/repository/repository.go#L442-L465). This was [added in 0.16.4](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/changelog/0.16.4_2024-02-04/issue-4529) to catch faulty hardware and bugs.

**Locks** are encrypted files in the repository, either shared or exclusive. They are [refreshed every 5 minutes](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/internal/repository/lock.go#L34-L43) and [count as stale after 30 minutes, or once their process is gone](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/internal/repository/lock_file.go#L245-L279). The design document says stale locks are tested when a new lock is made. In the code, [any conflicting lock blocks](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/internal/repository/lock_file.go#L179-L194), and only the [`unlock` command](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/cmd/restic/cmd_unlock.go#L50-L71) removes stale ones. After a crash, the user may have to run it. A Journal app should never ask for that.

### What `check` verifies

| Level | What it verifies |
|---|---|
| Any normal read | The file or blob [decrypts and matches its hash](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/internal/repository/repository.go#L1357-L1382). |
| `check` | Index files load. Every [indexed pack exists with the right size](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/internal/repository/checker.go#L190-L250). Every snapshot and directory listing is read, and [every file's blobs are in the index](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/internal/data/checker/checker.go#L139-L272). |
| `check --read-data-subset` | The next level, for a [numbered share, a percentage or a size](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/doc/045_working_with_repos.rst#L503-L552) of the packs. |
| `check --read-data` | [Every pack is read in full](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/internal/repository/checker.go#L376-L509): file hash, each blob, and the pack's list of contents against the index. |

A failed pack is [read a second time](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/internal/repository/checker.go#L356-L374), to tell a passing glitch from real damage. `check` takes an [exclusive lock](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/cmd/restic/cmd_check.go#L242-L249) and ends by printing the [exact repair commands to run](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/cmd/restic/cmd_check.go#L410-L423).

What it cannot detect:

- **Damaged file contents, by default.** The plain `check` [does not read them](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/doc/045_working_with_repos.rst#L482-L485).
- **A missing snapshot, or a repository rolled back to an older state.** It checks only the snapshots it finds, and nothing records how many there should be (inference). The threat model says restic is ["not designed to detect"](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/doc/design.rst#L802-L806) targeted deletion.
- **Damage to key files other than the one used.** We found no code in `check` that reads them.
- **Data that was already wrong when restic read it** (inference).

### How repair works

The documented format has no spare data to rebuild damaged bytes from. Repair therefore means keeping what is intact and removing references to the rest:

- `repair index` [rebuilds the index from the packs](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/internal/repository/repair_index.go#L15-L103).
- `repair packs` [saves a copy of each damaged pack](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/cmd/restic/cmd_repair_packs.go#L69-L92), then [moves the intact blobs to new packs](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/internal/repository/repair_pack.go#L13-L78).
- `repair snapshots` [removes unreadable content, which loses data](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/cmd/restic/cmd_repair_snapshots.go#L26-L45). It has a dry run.
- `recover` [builds a snapshot from unreferenced directories](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/cmd/restic/cmd_recover.go#L22-L25), for example after an accidental deletion.
- Running a new backup can [heal old snapshots](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/doc/077_troubleshooting.rst#L190-L195) if the source files still exist.

The guide says to [copy the repository before repairing](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/doc/077_troubleshooting.rst#L98-L114). No command repairs `config` or key files. If every key file is lost, so is all the data. Deer Dairy should keep more than one copy of its own wrapped key.

### Threat model

restic [publishes one](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/doc/design.rst#L715-L831), and Deer Dairy should too.

- **It promises** that stored content and metadata cannot be read without the Passphrase, that changes can be detected, and that altered data will not be decrypted.
- **It assumes** the computer is trusted, the program is genuine, and the Passphrase is not shared.
- **It excludes** protection against deleting files at the storage location, a compromised computer, and revoking a leaked master key without re-encrypting everything.
- **It admits** that someone who can read the storage can guess Passphrases offline, estimate backup sizes, and learn from access patterns.

The same points apply to Journal backups kept in a synced or shared folder. The trusted-computer assumption is a bigger limit for Deer Dairy, where the unlocked Journal is open on that computer every day (inference).

### Fit with data that changes daily

- **Many small writes.** A backup run always finishes by [writing out its unfilled packs and its index](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/internal/repository/repository.go#L658-L701), and then [saves a snapshot](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/internal/archiver/archiver.go#L956-L991). Used as a live store, one edited entry would mean at least a data pack, a directory pack, an index file and a snapshot (inference).
- **Deletion is slow and partial.** Deleting a snapshot [leaves its data in place](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/doc/060_forget.rst#L75-L78) until `prune` runs, and `prune` [tolerates 5% unused data by default](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/cmd/restic/cmd_prune.go#L81). Someone who deletes a Journal entry expects it to be gone.
- **No partial update.** Changing even a tag on a snapshot means [writing a new file](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/doc/design.rst#L424-L431).

These are sensible trade-offs for backups and poor ones for an editor. They point to two kinds of storage: a transactional store for entries, tags and settings, and write-once encrypted files for backups and possibly attachments.

## Not verified

- Nothing was run, so behaviour under real crashes, damage or disk faults is taken from code and documents.
- We did not look for an independent security audit of restic.
- We did not measure restic's speed or storage use with Journal-sized data.

## Questions for later tickets

1. **#14:** Do attachments live inside the main store, or beside it as write-once encrypted files? The second option needs restic's write order and a cleanup step.
2. **#15:** Does "one passphrase per installation" rule out a recovery code? It would be a second key slot, not a second user. restic's answer to a lost Passphrase is that the data is [irrecoverably lost](https://github.com/restic/restic/blob/c1812b9fb6f13c8ca8ba9edc47af12fb32da57ca/doc/030_preparing_a_new_repo.rst#L80-L86).
3. **#15 and #19:** After a Passphrase change, old backups still open with the old Passphrase. Does the app explain this, or offer to replace them?
4. **#19:** When an entry is deleted, how long may it survive in backups?
5. **#19:** Where does the app record which backups should exist, so that it can notice a missing or outdated one?
6. **#14 and #15:** Which facts stay readable before unlocking? The key settings must. restic's example argues for adding the format version, and for leaving out anything about the owner.
