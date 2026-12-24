# SQLite options for encryption and full-text search in Go

Research for [#5](https://github.com/papito/deerdairy/issues/5). It feeds [#14](https://github.com/papito/deerdairy/issues/14) (storage and encryption design) and [#16](https://github.com/papito/deerdairy/issues/16) (search).

Versions are those current on 24 December 2026. "Measured" marks a result from small programs written for this ticket and run on one Mac; [What was run](#what-was-run) has the details. "Inference" marks a conclusion of ours that no source states.

## Short answer

- **Four actively maintained SQLite drivers build for macOS, Windows and Linux without a C compiler**: modernc, ncruces, gosqlite and liustack. All four support FTS5. The first three can also encrypt the database file.
- **No established C-free driver promises to detect tampering.** The encryption in modernc and ncruces hides content but does not authenticate it. Of those we tested, only gosqlite's `vault` does, and that project is seven months old.
- **The mature options with authentication need C**: SQLCipher and SQLite3 Multiple Ciphers.
- **We found no published audit of any SQLite encryption option**, with or without C. Go's own AES-GCM has been audited.
- **Every encrypting option we tested kept plaintext out of the database, journal, WAL and temporary files.** Without encryption, a large sort writes plaintext to a temporary file, even when the database itself is in memory. `PRAGMA temp_store=MEMORY` stops that.
- **An in-memory search index is practical.** Reading, decrypting and indexing 10,000 entries of 300 words took 0.43 seconds (measured).
- **No option detects an older copy of the whole file put back in place**, unless something outside the file records the latest version.

## Recommendations

### Storage and encryption (#14)

1. **Encrypt each record, and keep the search index in memory.** Store entries as authenticated ciphertext (AES-256-GCM from Go's standard library) in an ordinary SQLite file. At unlock, decrypt them and build the FTS5 index in a `:memory:` database. Any record that was changed or swapped is refused, the cipher code is audited, and the file format does not depend on the driver. The cost is more code of our own, and the file still shows how many records there are, how large they are and which ones changed.
2. **Runner-up: encrypt the whole database with ncruces and Adiantum.** It needs far less code, hides the number and size of records, and lets the FTS5 index live on disk. Choose it if those matter more than a promise to detect tampering. Use WAL mode, turn on page checksums, and derive the key ourselves.
3. **If a C compiler in release builds is acceptable, use SQLite3 Multiple Ciphers.** It is the strongest ready-made option: every page is authenticated and temporary files are encrypted.
4. **Do not build on gosqlite `vault` or Turso encryption yet.** Both are worth another look in a year.

For option 1, use modernc. It has FTS5 built in and runs SQLite's own file-handling code. For option 2, use ncruces.

Whichever is chosen:

- Run `PRAGMA temp_store=MEMORY` on **every** connection, including in-memory ones.
- Keep attachments beside the database as separately encrypted files.
- Never write an unencrypted FTS5 index to disk. It contains the words of the Journal.
- Run the storage tests on Windows and Linux in CI. File locking and WAL differ by system, and only macOS is tested by hand.

### Search (#16)

1. **Start with `porter unicode61 remove_diacritics 2`.** It covers English word forms and accents.
2. **Search the last word typed as a prefix** (`"run"*`), so results appear while typing.
3. **For languages without spaces, split text in Go before indexing**, for example into overlapping pairs of characters. SQLite's own tokenizers miss two-character words, which are common in Chinese and Japanese.
4. **Treat the index as disposable.** If it can always be rebuilt from the entries, the tokenizer can change later without a data migration.

## Drivers

### Without a C compiler

All of these built with `CGO_ENABLED=0` for macOS, Windows and Linux, on both amd64 and arm64 (measured). Only the macOS arm64 builds were run.

| | modernc | ncruces | gosqlite | liustack | Turso |
|---|---|---|---|---|---|
| Version | [1.64.0](https://github.com/modernc-org/sqlite/tree/v1.64.0) | [0.39.0](https://github.com/ncruces/go-sqlite3/tree/v0.39.0) | [0.17.0](https://github.com/go-again/sqlite/tree/v0.17.0) | [0.16.0](https://github.com/liustack/sqlite/tree/v0.16.0) | [0.8.4](https://github.com/tursodatabase/turso/tree/ce6ce5f9d92e3f508a57f10f8290b924247ad610/bindings/go) |
| How it avoids C | SQLite translated to Go | SQLite compiled to Wasm, then translated to Go | Built on modernc | SQLite compiled to Go assembly | Ships prebuilt Rust libraries |
| SQLite version | 3.54.1 | 3.55.0 | 3.54.1 | 3.54.1 | Rewrite, reports 3.50.4 |
| Encryption | AES-256-XTS | Adiantum or AES-XTS | Adiantum, AES-XTS, or authenticated `vault` | None | AES-GCM or AEGIS, experimental |
| Detects changed data | No | Not claimed; see [checksums](#adiantum-with-checksums) | Only `vault` in authenticated mode | No | Not tested |
| FTS5 | Built in | [Separate package](https://github.com/ncruces/go-sqlite3/blob/v0.39.0/ext/fts5/fts5.go) | Built in | Built in | [No](https://github.com/tursodatabase/turso/blob/ce6ce5f9d92e3f508a57f10f8290b924247ad610/COMPAT.md); has its own search |
| Tokenizers written in Go | No API found | Yes | Yes | Yes | Not checked |
| License | BSD-3-Clause | MIT | Apache-2.0 | MIT | MIT |
| Latest release | 1 December 2026 | 9 December 2026 | 24 December 2026 | 24 December 2026 | 20 November 2026 |
| Repository created | 2017 | 2023 | May 2026 | November 2026 | 2023 |

All these licenses are [compatible with GPL-3](https://www.gnu.org/licenses/license-list.html).

Points that matter for the choice:

- **Most of these depend on one or two people.** One author wrote over 90% of the commits in ncruces, for example.
- **modernc's encryption is three weeks old.** It arrived in 1.64.0 on 1 December 2026. That release [refuses WAL mode](https://github.com/modernc-org/sqlite/blob/v1.64.0/vfs/xts/doc.go). WAL support is [in the changelog as 1.64.1](https://github.com/modernc-org/sqlite/blob/a563a4309028385c3560f8ba1b71ffb853fc93d9/CHANGELOG.md), which was not tagged when we checked.
- **ncruces replaces SQLite's file handling with its own Go code**, which its author calls ["not as battle tested as the original"](https://github.com/ncruces/go-sqlite3/blob/v0.39.0/vfs/README.md). Versions before [0.35.3](https://github.com/ncruces/go-sqlite3/releases/tag/v0.35.3) could [corrupt WAL databases on Windows](https://github.com/ncruces/go-sqlite3/issues/404) under heavy concurrent writes.
- **ncruces limits each connection to [256 MB of memory](https://github.com/ncruces/go-sqlite3/blob/v0.39.0/wrap.go#L19-L28)** by default and [panics](https://github.com/ncruces/go-sqlite3/blob/v0.39.0/conn.go#L523) when it runs out. Storing a 100 MB value in one step did this (measured).
- **Turso is not SQLite.** It is a separate database engine that reads SQLite files. Its driver [needs a flag](https://github.com/tursodatabase/turso/blob/ce6ce5f9d92e3f508a57f10f8290b924247ad610/docs/sql-reference/experimental-features.mdx) to enable encryption, and we found no bundled library for Windows on arm64.
- **zombiezen and glebarez** are other wrappers around modernc. They add nothing for encryption or search.

### With a C compiler

| | SQLCipher | SQLite3 Multiple Ciphers | mattn/go-sqlite3 |
|---|---|---|---|
| Version | [4.22.0](https://github.com/sqlcipher/sqlcipher/tree/v4.22.0) | [2.8.0](https://github.com/utelle/SQLite3MultipleCiphers/tree/v2.8.0) | [1.14.55](https://github.com/mattn/go-sqlite3/tree/v1.14.55) |
| Encryption | [AES-256-CBC with HMAC-SHA512](https://www.zetetic.net/sqlcipher/design/) | [Eight schemes](https://utelle.github.io/SQLite3MultipleCiphers/docs/ciphers/cipher_overview/); default ChaCha20-Poly1305 | None |
| Detects a changed page | Yes | Yes, with the default and other modern schemes | No |
| Temporary files | [Not encrypted; must be kept in memory](https://www.zetetic.net/sqlcipher/design/) | [Encrypted since 2.6.0, in memory by default](https://utelle.github.io/SQLite3MultipleCiphers/docs/architecture/arch_temp_files/) | Plain |
| Ready-made Go driver | None current | None established | It is one |
| License | BSD-3-Clause | MIT | MIT |
| Latest release | 15 December 2026 | 10 December 2026 | 13 December 2026 |

- **SQLCipher 5 is close.** [Release candidate 1](https://github.com/sqlcipher/sqlcipher/releases/tag/v5.0.0-rc.1) switches to AES-256-GCM and cannot read version 4 files by default. Its authors say not to use it in production yet.
- **The known Go wrapper for SQLCipher is abandoned.** [go-sqlcipher](https://github.com/mutecomm/go-sqlcipher) last released in December 2020 and has none of the fixes since.
- **SQLite3 Multiple Ciphers works inside mattn's driver.** We replaced mattn's bundled SQLite source with the SQLite3 Multiple Ciphers one and it built and ran unchanged (measured). The key must go in the connection string, because mattn runs a `PRAGMA` that reads the file before any connection hook. We would have to maintain that swap ourselves. The existing wrappers, such as [sqlite3mc-go](https://github.com/thelemail/sqlite3mc-go), are weeks old.
- **Building with C is the main cost.** Each system needs its own compiler, either [a cross-compiler](https://github.com/mattn/go-sqlite3/blob/v1.14.55/README.md#cross-compile) or a build machine per system. The C-free drivers need only Go.
- **SQLite's own encryption extension (SEE) does not fit.** Its [license](https://sqlite.org/see/doc/release/www/readme.wiki) forbids distributing the source, which GPL-3 requires.
- **go-libsql does not fit.** It needs C and [does not support Windows](https://github.com/tursodatabase/go-libsql).

We also found new pure-Go projects that read SQLCipher files, but none is a complete database driver. [tosuke/go-sqlcipher](https://github.com/tosuke/go-sqlcipher) is read-only, and [hanzoai/sqlcipher](https://github.com/hanzoai/sqlcipher) only converts files and pages.

## Does the encryption detect tampering?

Encryption can hide content without noticing changes to it. Authenticated encryption adds a check value (a tag) to each piece, so altered data is refused.

We flipped 200 random bits, one at a time, in a copy of each database and then read back every entry and attachment. "Not read" means the flip landed somewhere this check does not look, mostly the search index. We also put back old copies of single 4 KB blocks after an edit.

| Setup (measured) | Refused | Wrong data returned | Not read | Old blocks accepted |
|---|---|---|---|---|
| No encryption | 1 | 71 | 128 | 60 of 60 |
| ncruces AES-XTS | 1 | 71 | 128 | 60 of 60 |
| modernc AES-XTS | 1 | 71 | 128 | 60 of 60 |
| ncruces Adiantum | 94 | 0 | 106 | 60 of 60 |
| ncruces Adiantum with checksums | 106 | 0 | 94 | 60 of 60 |
| gosqlite Adiantum | 94 | 0 | 106 | 60 of 60 |
| gosqlite `vault`, authenticated | 105 | 0 | 95 | 1 of 10 |
| SQLite3 Multiple Ciphers, four schemes | 106 to 108 | 0 | 92 to 94 | 60 of 60 |
| Each record sealed with AES-256-GCM | 200 of 200 | 0 | – | Not tested |

What this shows:

- **AES-XTS noticed changes no better than no encryption at all.** One flipped bit scrambles 16 bytes, and SQLite usually returns them as if they were text. Both [ncruces](https://github.com/ncruces/go-sqlite3/blob/v0.39.0/vfs/xts/README.md) and [modernc](https://github.com/modernc-org/sqlite/blob/v1.64.0/vfs/xts/doc.go) say so in their documentation.
- **Adiantum scrambles the whole 4 KB page**, so SQLite usually notices the damage. That is a side effect. Its documentation [does not promise protection against tampering](https://github.com/ncruces/go-sqlite3/blob/v0.39.0/vfs/adiantum/README.md).
- **Page tags do not stop an old page being put back.** That includes SQLCipher's format and the other three schemes tested in SQLite3 Multiple Ciphers.
- **`vault` refused nine of ten old blocks.** In a separate check, the block it accepted was its header, which returned the whole database to its previous state. Its documentation [says this needs a counter kept outside the file](https://github.com/go-again/sqlite/blob/v0.17.0/docs/guides/vault.md#tamper-evidence-and-rollback-resistance).
- **Every setup accepted an older copy of the whole file.** Sealed records have the same limit, and an attacker could also delete a record or restore an older version of one unless a separate sealed list covers them (inference).

AES-XTS and Adiantum are also deterministic: the same content at the same place always encrypts to the same bytes. Someone with two backups can see which blocks changed. SQLCipher and the modern schemes in SQLite3 Multiple Ciphers use fresh random values for each write and do not have this weakness.

### Adiantum with checksums

ncruces can add SQLite's [8-byte page checksum](https://sqlite.org/cksumvfs.html), which is then encrypted together with the page. In theory this detects tampering as well as damage. A changed page decrypts to random bytes, so its checksum matches by chance only once in 2^64. The general result is [Bellare and Rogaway's "encode-then-encipher"](https://www.cs.ucdavis.edu/~rogaway/papers/encode.pdf), and it needs a cipher that scrambles the whole block, as [Adiantum](https://eprint.iacr.org/2018/720) does and AES-XTS does not.

Treat this as our inference, not a guarantee:

- ncruces does not claim it, and nobody has reviewed it.
- gosqlite's documentation [says the opposite about its own version](https://github.com/go-again/sqlite/blob/v0.17.0/vfs/crypto/doc.go): that checksums under encryption are "trivially forged". Part of its reason does not apply here. gosqlite accepts a block of zeros as valid, and [ncruces has no such exception](https://github.com/ncruces/go-sqlite3/blob/v0.39.0/vfs/adiantum/hbsh.go).

**We found a failure in this combination.** With checksums on, a rollback journal and FTS5, a large import stopped with `IOERR_DATA` (measured, repeatable). It did not happen in WAL mode, without checksums, or without Adiantum. The likely cause is that SQLite reads a page it has reserved but not yet written. That page is all zeros on disk, decrypts to random bytes and fails its checksum. We did not find an existing report. Use WAL mode if this route is chosen.

### Audits

- **SQLCipher:** we found no published audit. Its vendor cites ["long-term community and customer scrutiny by trusted security researchers"](https://www.zetetic.net/sqlcipher/comparison/) without linking a report.
- **SQLite3 Multiple Ciphers, ncruces, modernc, gosqlite and the [Adiantum library](https://github.com/lukechampine/adiantum):** we found none. modernc publishes a detailed [threat model](https://github.com/modernc-org/sqlite/blob/v1.64.0/THREAT-MODEL.md) of its own.
- **Go's standard library:** [audited by Trail of Bits](https://go.dev/blog/tob-crypto-audit) in 2025, including AES-GCM, HKDF and the random number generator, with one low-severity finding in unsupported code. The published scope does not list Argon2 or ChaCha20-Poly1305, which live outside the standard library.

An audit we did not find may still exist.

### Keys

Leave key derivation out of the driver. ncruces turns text into a key with Argon2id, but uses [the same fixed salt for every database](https://github.com/ncruces/go-sqlite3/blob/v0.39.0/vfs/adiantum/adiantum.go#L15) unless the build changes it. modernc [accepts only a finished 32-byte key](https://github.com/modernc-org/sqlite/blob/v1.64.0/vfs/xts/doc.go). Derive a key from the Passphrase with our own random salt and use it to unlock a random data key, as the [restic research](https://github.com/papito/deerdairy/issues/4) suggests. Where possible, give the driver the key through a `PRAGMA` or function call, since connection strings can end up in logs. SQLite3 Multiple Ciphers inside mattn is the exception described above.

## What plaintext can reach the disk

We filled each database with a marker word, then searched every file for it: after a commit, during an open transaction, during a large sort, and after closing. On macOS, SQLite's temporary files have no name once opened, so we read them through the program's open file handles.

| Place | Plain SQLite | Every encrypting option tested | How to prevent it |
|---|---|---|---|
| Database file | Found | Not found | Encrypt pages or records |
| Rollback journal | Found | Not found | Same |
| WAL | Found | Not found | Same |
| `-shm` file beside the WAL | Not found | Not found | Holds page numbers and [checksums of page content](https://github.com/modernc-org/sqlite/blob/a563a4309028385c3560f8ba1b71ffb853fc93d9/THREAT-MODEL.md), not text |
| Temporary files | Found 24,000 times in one sort | Not found | `PRAGMA temp_store=MEMORY` |
| Temporary files of a `:memory:` database | Found | – | `PRAGMA temp_store=MEMORY` |
| Memory written to swap | Not tested | Not tested | No SQLite setting; see below |

- **[Temporary files](https://sqlite.org/tempfiles.html)** hold sorts, temporary tables, `VACUUM` copies and undo data for single statements. The journal and WAL are always on disk, and `temp_store` does not affect them. SQLite's documentation is unclear about undo data, but [the source](https://github.com/sqlite/sqlite/blob/version-3.55.0/src/pager.c#L4610) keeps it in memory with this setting.
- **`temp_store` applies to one connection.** Go's `database/sql` opens connections as needed, so set it in the connection string or a connection hook.
- **Drivers that encrypt temporary files do so only when the main database is encrypted.** With modernc, if an encrypted database is attached to a plain one, [temporary files are plain](https://github.com/modernc-org/sqlite/blob/v1.64.0/vfs/xts/doc.go).
- **FTS5 tables hold the text twice**: a copy of each entry, plus an index of its words. [Contentless tables](https://sqlite.org/fts5.html#contentless_tables) drop the copy, but the index still lists every word and its position. We rebuilt a sentence from one (measured).
- **Deleted text stays in an FTS5 index** until it is merged away, and `secure_delete` alone [does not remove it](https://sqlite.org/pragma.html#pragma_secure_delete). FTS5 has [its own setting](https://sqlite.org/fts5.html#the_secure_delete_configuration_option). This matters little when the index is encrypted or only in memory.
- **A file deleted later may still be recoverable** from the drive, snapshots or backups, so prevent the write rather than cleaning up after it.

**Swap.** While the Journal is unlocked, its text and key are in memory, and the operating system may write memory to disk. That applies to every option here.

- macOS [encrypts its swap files](https://support.apple.com/guide/security/role-of-apple-file-system-seca6147599e/web).
- Windows has [a setting to encrypt the paging file](https://learn.microsoft.com/en-us/windows-server/administration/windows-commands/fsutil-behavior), changed by an administrator. We did not confirm the default.
- Linux depends on how it was installed. We did not check distributions.
- SQLCipher [locks and wipes its own memory](https://www.zetetic.net/sqlcipher/design/), but text passed to Go is outside its control.
- Go's [`runtime/secret`](https://pkg.go.dev/runtime/secret) can wipe temporary secrets, but is still experimental in Go 1.27 and does not prevent swapping.

The practical answer is to recommend full-disk encryption, lock the Journal after inactivity, and say plainly what is not covered.

## Whole database or individual records?

| | Whole database encrypted | Each record encrypted, index in memory | Whole Journal in memory, saved as one encrypted file |
|---|---|---|---|
| Visible without the key | File size, and which blocks changed | Record count, sizes, which records changed, and any plain columns | File size |
| Detects changed data | With SQLCipher, SQLite3 Multiple Ciphers or `vault` | Yes | Yes |
| Search index | On disk, encrypted | Rebuilt at unlock | Saved in the same file |
| SQL queries and migrations | Work normally | Encrypted fields must be handled in Go | Work normally |
| Work per save | A few pages | One record | The whole file |
| Depends on one driver's file format | Yes, unless SQLCipher's format is used | No | No |
| Encryption code to write | Almost none | Most | Little |

- **Per-record cost is small.** For 10,000 entries of 300 words, the whole unlock step took 426 ms, of which decryption was 23 ms. The index used 9 MB. Growth should be roughly linear (inference).
- **Bind each record to its identity.** Passing the record's table and ID as associated data made all 200 swapped records fail (measured).
- **Use a single connection for the in-memory database.** Each connection to `:memory:` [opens its own empty database](https://sqlite.org/inmemorydb.html), and Go's `database/sql` opens several unless limited.
- **Dates and tags are private too.** To hide them, encrypt them inside the record and load them into the in-memory database at unlock. Calendar and tag queries then run there.
- **The single-file option is simpler than it looks.** Serializing, encrypting and writing a 47 MB Journal, including its index, took about 30 ms (measured). It leaves no journal, WAL or index on disk. The drawbacks are that every save rewrites everything, and attachments must be kept outside. It is worth a prototype before settling #14.
- **The layers combine.** Encrypted records inside an Adiantum database would detect changes and also hide structure. We would do this only if hiding structure becomes a requirement.

## FTS5 and languages

Measured on the same nine short texts:

| Search | `unicode61` | `porter` + `unicode61` | `trigram` with `remove_diacritics 1` | liustack `multilingual1` |
|---|---|---|---|---|
| `run` finds "running" | No | Yes | Yes | No |
| `run*` finds "running" | Yes | Yes | Yes | Yes |
| `cafe` finds "café" | Yes | Yes | Yes | Yes |
| `lodz` finds "łódź" | No | No | No | Yes |
| `strasse` finds "Straße" | No | No | No | Yes |
| `bahn` finds "Straßenbahn" | No | No | Yes | No |
| `北京` in a Chinese sentence | No | No | No | Yes |
| `北京开会` in the same sentence | No | No | Yes | Yes |

- **Word forms:** [`porter`](https://sqlite.org/fts5.html#porter_tokenizer) is designed for English only. liustack also offers `porter multilingual1`.
- **Accents:** use [`remove_diacritics 2`](https://sqlite.org/fts5.html#unicode61_tokenizer). The default setting of 1 misses letters with two marks, as in Vietnamese. Letters such as `ł` and `ß` are not accented letters to FTS5, so replace them in Go before indexing.
- **Prefixes:** these always work. The [`prefix` option](https://sqlite.org/fts5.html#prefix_indexes) makes them faster at the cost of a larger index. At the size of a Journal it is probably unnecessary (inference).
- **Languages without spaces:** `unicode61` treats a whole phrase as one word. [`trigram`](https://sqlite.org/fts5.html#the_trigram_tokenizer) finds any text of three or more characters, but nothing shorter.
- **Custom tokenizers:** ncruces, gosqlite and liustack accept tokenizers written in Go. With any driver, we can prepare the text in Go and index the result. Highlighting then has to be done in Go too.
- **Bleve** is a Go search library that can [keep its index in memory](https://pkg.go.dev/github.com/blevesearch/bleve/v2#NewMemOnly) and supports [about 30 languages](https://github.com/blevesearch/bleve/tree/v2.6.4/analysis/lang), including Chinese, Japanese and Korean. It is the alternative if stemming beyond English becomes a requirement. We did not measure it.

## Attachments

Keep them **beside** the database, each as its own encrypted file, with a row in the database that points to it.

- **Speed:** SQLite's own tests found that separate files are faster [above about 100 KB](https://sqlite.org/intern-v-extern-blob.html). That test dates from 2011 and used no encryption.
- **Memory:** a Go program normally passes a stored value as one block. ncruces failed at 100 MB with default settings. Writing 300 MB in 1 MB pieces worked (measured), but only through SQLite's separate streaming interface.
- **Limits:** SQLite stops at [1 billion bytes per value](https://sqlite.org/limits.html) by default.
- **Upkeep:** every backup copies the attachments again as part of one growing file, and `VACUUM` needs [up to twice the database's size](https://sqlite.org/lang_vacuum.html) in free space.
- **What storing them inside would give us:** one file to move, and saves that cover the entry and its attachments together. With separate files, write the attachment first and the row last, then clean up files no row points to.

Large files should be encrypted in pieces so they can be streamed. The [age format](https://github.com/C2SP/C2SP/blob/main/age.md) does this with authenticated 64 KB chunks, and its Go library can [read from any position](https://pkg.go.dev/filippo.io/age@v1.4.0#DecryptReaderAt), which video needs. Use random file names. Sizes stay visible unless padded.

## Speed

10,000 entries of 300 words in WAL mode with an FTS5 index, on an Apple M5 Pro. One run each. A second run of the C-free drivers gave similar results; the C rows were run once.

| Setup (measured) | Import all | Save one entry | Search | Read all entries |
|---|---|---|---|---|
| ncruces, plain | 611 ms | 0.22 ms | 0.35 ms | 11 ms |
| ncruces, Adiantum with checksums | 1,217 ms | 0.46 ms | 0.39 ms | 39 ms |
| ncruces, AES-XTS | 1,555 ms | 0.52 ms | 0.42 ms | 93 ms |
| modernc, plain | 565 ms | 0.19 ms | 0.29 ms | 11 ms |
| modernc, AES-XTS (no WAL) | 548 ms | 0.68 ms | 0.30 ms | 36 ms |
| gosqlite `vault`, authenticated | 999 ms | 2.6 ms | 0.31 ms | 59 ms |
| liustack, plain | 460 ms | 0.17 ms | 0.20 ms | 9 ms |
| With C: plain | 447 ms | 0.16 ms | 0.16 ms | 9 ms |
| With C: ChaCha20-Poly1305 | 639 ms | 0.20 ms | 0.20 ms | 43 ms |
| With C: SQLCipher format | 848 ms | 0.26 ms | 0.23 ms | 77 ms |

**Speed should not decide this.** Nobody will notice these differences in a Journal. Save times are not strictly comparable, because the drivers do not all flush to disk the same way.

## What was run

- **Machine:** Apple M5 Pro, macOS, Go 1.27.5. Nothing was run on Windows or Linux.
- **Builds:** one small program per driver, built with `CGO_ENABLED=0` for `darwin`, `windows` and `linux` on `amd64` and `arm64`. mattn also builds this way, but opening a database then fails with a message that it needs C.
- **Plaintext search:** 400 entries, an FTS5 table and a 300 KB attachment, all containing a marker word. Cache set to 20 pages to force temporary files. Run in rollback-journal and WAL modes, with temporary files allowed on disk.
- **Tamper test:** the same data with raw keys and 4 KB pages. SQLite3 Multiple Ciphers 2.8.0 was tested with `chacha20`, `aegis`, `aes256gcm` and `sqlcipher`, built into mattn 1.14.55.
- **Speed test:** invented words with a natural-language-like distribution. Saves replace one entry and its index row with `synchronous=FULL`. The search figure is the median of 100 two-word searches, and the save figure is the median of 50.
- **In-memory index:** `porter unicode61 remove_diacritics 2`, contentless. Built from plain text in 370 ms with modernc and 445 ms with ncruces. The 426 ms figure also covers reading and decrypting, and used XChaCha20-Poly1305. The tests on sealed records used AES-256-GCM: we flipped one bit in each of 200 records, and tried to open each of the 200 under another record's ID.

The programs were throwaway and are not in the repository.

## Open questions

1. **What must stay hidden besides the text?** If the number, size and timing of entries must be hidden, encrypting each record is not enough.
2. **Is a C compiler in release builds acceptable?** If so, SQLite3 Multiple Ciphers becomes the strongest ready-made choice.
3. **Does the Journal need to notice an older copy being put back?** That needs a record outside the file, which also affects backup and restore ([#19](https://github.com/papito/deerdairy/issues/19)).
4. **Which languages must search handle in v1?** English-only word forms are easy. Anything more needs our own text preparation.
5. **How large can an attachment be, and must video support seeking?**
6. **Should we report the ncruces checksum failure?** We have a small program that reproduces it.
