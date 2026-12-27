# Journal format

This document describes the exact bytes of a Deer Dairy journal, so that anyone can write a program that reads one with its passphrase or recovery key. It describes format version 1 and content version 1. Real journals use them, so a [change of the format](#changing-the-format) now needs a new content version and an upgrade step.

[`read_journal.py`](format/read_journal.py) is such a program. It was written in Python from this document alone. To check a program of your own, use the [sample journal](format/sample-journals/1), whose folder is named after the content version:

| In `format/sample-journals/1` | |
|---|---|
| `journal` | A journal with a recovery key |
| `older-copy` | A copy of it from before its passphrase was changed, when it had no recovery key |
| `secrets.json` | The passphrases of both and the recovery key of `journal`, all made up |
| `journal.json`, `older-copy.json` | What a program should find in them. Versions, keys and the names of the encrypted files are left out |
| `fields.json` | Every field that a journal can have. `storage` has the fields of the JSON objects that this document describes, and `content` those of the [records' content](#content-of-the-records) by `kind`. `items.id` is the field `id` of the objects in `items` |

`journal` has every one of these fields.

## Conventions

- ‖ joins bytes. Text is UTF-8. Binary numbers are written with the most significant byte first. Hex is always lowercase.
- JSON never has the same name twice in one object. A string can contain any Unicode character, including U+0000, but never half of a surrogate pair.
- Examples show bytes in hex. Long values continue on indented lines. To join them, remove the line breaks and the two spaces after them.
- The values in the examples were made with Python's `cryptography` package, not with Deer Dairy, and the app is tested against them.

## Standards

All the cryptography is standard. Python's `cryptography` package, version 51 or later, has everything you need.

| Name | Defined in |
|---|---|
| AES-256-GCM | NIST SP 800-38D |
| Argon2id | RFC 9106 |
| HKDF | RFC 5869 |
| HPKE | RFC 9180 |
| X-Wing (ML-KEM-768 with X25519) | draft-connolly-cfrg-xwing-kem, and [below](#with-the-recovery-key) |
| ML-KEM-768 | FIPS 203 |
| X25519 | RFC 7748 |
| SHA-256 | FIPS 180-4 |
| SHA3-256, SHAKE-256 | FIPS 202 |
| Unicode NFC | Unicode Standard Annex 15 |

## Files

A journal is an SQLite database, `journal.db`, and a folder, `attachments`, with the [attachments](#attachments) and the files made from them, such as thumbnails. Both the [tables](#database) and the files hold encrypted pieces. To read the database, you need SQLite 3.37 (from 2021) or later.

If there is a file `journal.db-journal` next to `journal.db`, a save is running or was interrupted. After an interruption, SQLite needs that file to undo the save, and does so when it opens the database. Close the app first, always copy these two files together, and let SQLite write to the copy. The database never uses a write-ahead log, so there is no `journal.db-wal`.

Files whose names start with `journal.db.tmp` are left over from an unfinished repair. Files whose names are 32 hexadecimal digits followed by `.tmp` or `.tmp-journal` are left over from an unfinished backup. `checks.json` is where the app notes how far it has checked the attachments. None of them is part of the journal.

## Keys

| Key | Where it comes from | What it encrypts |
|---|---|---|
| Master key | 32 random bytes. A change of the passphrase or recovery key [replaces it](#changing-the-passphrase-or-recovery-key) | Nothing directly |
| Record key | [Derived from the master key](#keys-made-from-the-master-key) | Records |
| Summary key | [Derived from the master key](#keys-made-from-the-master-key) | The [protected summary](#protected-summary), and the body of the key slots |
| File keys | 32 random bytes for each file, stored in its [record](#attachments) | One file in `attachments` |
| Passphrase key | [Argon2id](#passphrase-key) | The master key |
| Recovery key pair | [The recovery key](#recovery-key) | The master key |

To open a journal, use the passphrase or the recovery key to [unlock the master key](#master-key), then derive the other keys from it. [Reading a journal](#reading-a-journal) lists all the steps.

## Encrypted pieces

Every encrypted piece is AES-256-GCM with a random 12-byte nonce, stored as nonce ‖ ciphertext ‖ 16-byte authentication tag. The only exception is the master key [locked with the public key](#with-the-recovery-key).

### Associated data

The associated data of a piece says what it is and where it belongs, so that a piece moved to another place cannot be decrypted. It is a list of fields: the kind first, then the fields in the table. Each field, including the kind, is written as its length (an 8-byte number), followed by the field itself.

| Kind | Fields after the kind |
|---|---|
| `record` | The record's 16-byte identifier |
| `group` | The group's number, one byte |
| `top` | None |
| `file piece` | The 16-byte identifier of the file's record, the position of the piece and the number of pieces. The last two are 8-byte numbers, and the first position is 0 |
| `key slot` | The columns `header`, `by_passphrase` and `by_recovery_key` of the [key slot](#key-slots) |
| `master key by passphrase` | The `header` column |
| `master key by recovery key` | The `header` column. This is not used as associated data, but as [HPKE's `info`](#with-the-recovery-key) |

A column that is `NULL` counts as a field of length 0.

```text
record identifier = 202122232425262728292a2b2c2d2e2f
associated data of the record = 00000000000000067265636f72640000000000000010202122232425262728292a2b2c2d2e2f
associated data of group 32 = 000000000000000567726f7570000000000000000120
associated data of top = 0000000000000003746f70
```

## Keys made from the master key

Each key is 32 bytes of HKDF-SHA-256 output, with the master key as input, no salt (which is the same as a salt of 32 zero bytes), and one of these texts as `info`:

| Key | `info` |
|---|---|
| Record key | `deerdairy/v1/records` |
| Summary key | `deerdairy/v1/summary` |

```text
master key = 000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f
record key = bb119c39d3495081c453e8a8b1b50cacd89b962ef16fb6a9f139c5c8c763be53
summary key = 6e2664e71af0fc03eedb66114307f1f3c84bab87173e5b30e7b435791e9db6ba
```

## Passphrase key

1. Normalize the passphrase to Unicode NFC, because the same letter can be typed in different forms. Every character counts, including spaces at the start and end.
2. Run Argon2id version 1.3 (0x13) on it with the salt and settings from the [header](#header), and without a secret or associated data, to get 32 bytes.

| Setting | New journals | Accepted |
|---|---|---|
| Salt | 16 random bytes | 16 bytes |
| Memory, in KiB | 262144 (256 MiB) | 262144 to 1048576 |
| Passes | 3 | 3 to 12 |
| Threads (lanes) | 4 | 4 to 16 |

Deer Dairy refuses other settings. Weaker ones would make the passphrase easier to guess, and higher ones would let a changed file use too much memory or time.

With the settings of new journals:

```text
passphrase = crème brûlée at ½ past 7
salt = 404142434445464748494a4b4c4d4e4f
passphrase key = 0a17fad00a786de2eb55adec42efbf2b4768cf24d5504d73a4a433db0de0f5e7
```

## Recovery key

### The code

The recovery key is 16 random bytes, written as 28 characters, in seven groups of four with dashes between them. The characters for the values 0 to 31 are, in this order, `0123456789ABCDEFGHJKMNPQRSTVWXYZ`. This alphabet is known as Crockford's Base32.

1. Calculate the 12-bit check of the 16 bytes: CRC-12/GSM, with polynomial 0xD31 (0x1D31 with its leading bit), initial value 0, no reflection, and a final XOR with 0xFFF. The check of the text `123456789` is 0xB34.
2. Append the check to the 128 bits, which gives 140 bits.
3. Write every 5 bits as one character, starting with the most significant.

When reading a code, ignore spaces and every kind of dash (Unicode category Pd), accept lowercase, and read O as 0, and I and L as 1. If what is left has a character that is not in the alphabet, is not 28 characters long or does not match its check, the code was mistyped. The check notices every mistake in one or two characters, including any two characters that were swapped. Of all other mistakes, about 1 in 4,096 goes unnoticed.

### The key pair

1. The private key is 32 bytes of HKDF-SHA-256 with the 16 bytes as input, no salt, and `deerdairy/v1/recovery-key` as `info`.
2. It is the private key of HPKE's KEM 0x647A, which combines ML-KEM-768 and X25519 and is also called X-Wing. If your library wants two separate keys, take 96 bytes of SHAKE-256 of the private key: the first 64 are the ML-KEM-768 seed (d ‖ z in FIPS 203), and the last 32 are the X25519 private key.
3. The public key is the ML-KEM-768 public key (1,184 bytes) ‖ the X25519 public key (32 bytes).

```text
random bits = de92c4981cf7ff0686f7add6c44de06f
check = c15
recovery key = VT9C-960W-YZZG-D1QQ-NQBC-8KF0-DZ0N
private key = ee89cd299d2a4e35f52eafd1e9aa16698c6e309c1dcd5ea58b6b391537751627
SHA-256 of the public key = a6318d9176e0e49d4e6762429a5a2709c9e469ca7a96067dec27b57c4331f118
```

## Database

```sql
CREATE TABLE keys_a (header TEXT NOT NULL, by_passphrase BLOB NOT NULL, by_recovery_key BLOB, body BLOB NOT NULL, checksum BLOB NOT NULL) STRICT;
CREATE TABLE keys_b (header TEXT NOT NULL, by_passphrase BLOB NOT NULL, by_recovery_key BLOB, body BLOB NOT NULL, checksum BLOB NOT NULL) STRICT;
CREATE TABLE top (data BLOB NOT NULL) STRICT;
CREATE TABLE groups (number INTEGER PRIMARY KEY, data BLOB NOT NULL) STRICT;
CREATE TABLE records (id BLOB PRIMARY KEY, data BLOB NOT NULL) STRICT, WITHOUT ROWID;
```

Every `data` column is an encrypted piece that contains one JSON object. The app opens only a database with exactly these tables and nothing else.

All the examples below belong to one journal. It uses the keys above, has no recovery key, and contains one record and one attachment.

## Key slots

`keys_a` and `keys_b` each hold one row. The two rows are the same, so that the other one can be used if one is damaged. A key slot is damaged if its row is missing, if SQLite cannot read it, if it does not match its checksum, or if its header has [settings that are not accepted](#passphrase-key). If both are damaged, the journal cannot be opened.

| Column | Contents |
|---|---|
| `header` | The [header](#header) |
| `by_passphrase` | The master key, [locked with the passphrase](#with-the-passphrase) |
| `by_recovery_key` | The master key, [locked with the public key](#with-the-recovery-key) made from the recovery key, or `NULL` if there is no recovery key |
| `body` | The [body](#body) |
| `checksum` | SHA-256 of the other four columns, in this order. Each is written as its length (an 8-byte number), followed by its bytes |

As in associated data, `NULL` counts as a field of length 0.

If the checksum is right but the master key cannot be decrypted, the passphrase or recovery key is wrong. The checksum does not show that a key slot is genuine, because anyone can calculate it.

```text
key slot checksum = f9ec8f9591237d0d146da0e4fa3789977616784c6f75d9d8b4781b124745f625
```

### Header

The header is not encrypted. It is a JSON object. The other columns depend on its exact bytes, so use them as they are stored. Do not parse the JSON and write it again.

| Field | Meaning |
|---|---|
| `journal` | The journal's random 16-byte identifier, in hex. Its backups have the same one |
| `formatVersion` | 1 |
| `oldestAppVersion` | The oldest version of Deer Dairy that can open this format, such as `1.0.0` |
| `salt` | The salt for the [passphrase key](#passphrase-key), in hex |
| `memory` | The memory that Argon2id uses, in KiB |
| `passes` | The number of Argon2id passes |
| `threads` | The number of Argon2id threads (lanes) |

```text
header = {"journal":"606162636465666768696a6b6c6d6e6f","formatVersion":1,"oldestAppVersion":"1.0.0","salt
  ":"404142434445464748494a4b4c4d4e4f","memory":262144,"passes":3,"threads":4}
```

Later formats can have other columns and other header fields. They keep the names `keys_a` and `keys_b`, the header as the first column with `formatVersion` and `oldestAppVersion` in it, and, as the last column, the checksum of all other columns. Every column will be `TEXT`, `BLOB` or `NULL`. An older program can therefore always tell that a journal is too new for it.

### Master key

The 32 bytes of the master key are encrypted once with the passphrase key and, if there is a recovery key, once more with its public key.

#### With the passphrase

An [encrypted piece](#encrypted-pieces) of kind `master key by passphrase`, encrypted with the passphrase key.

```text
locked with the passphrase key = 505152535455565758595a5bb1ea4a911439b301a2358bd16e26684e5523a096e8f6864615563ba9865eb2803fdb9a82
  f90ccea92e2f94937464e35c
```

#### With the recovery key

The master key is encrypted with HPKE (RFC 9180) to the public key, so locking it does not need the recovery key itself:

- KEM 0x647A (ML-KEM-768 with X25519), KDF 0x0001 (HKDF-SHA-256) and AEAD 0x0002 (AES-256-GCM)
- Base mode, one message, and no associated data
- `info` is built in the same way as [associated data](#associated-data), with the kind `master key by recovery key`

It is stored as the encapsulated key (1,120 bytes) ‖ ciphertext (32 bytes) ‖ authentication tag (16 bytes).

If your library has HPKE but not this KEM, you can build it from ML-KEM-768 and X25519. The encapsulated key is the ML-KEM-768 ciphertext (1,088 bytes) ‖ an X25519 public key that was made for this one message (32 bytes). HPKE uses 0x647A as `kem_id`. Its `shared_secret` is SHA3-256 of these values, joined in this order, without any further steps:

1. the shared secret of ML-KEM-768
2. the shared secret of X25519
3. the X25519 public key from the encapsulated key
4. the X25519 public key made from the recovery key
5. the six bytes `5c2e2f2f5e5c`

The example journal has no recovery key. With the header and the recovery key from the examples above, `by_recovery_key` could be:

```text
locked with the public key = b290bea22ce1eb019a10ff16306c35877dc38ec25feac4d5e4eb36c7f134946fc0dc95ef43f94cdb2fdb7921a93ceceb
  fab0bb3a3b6f1bc4c33ae10497932d07f159e0a060b8d56defc522ccd053ecbd6fecbc990b8270d5da36155ef3697d1c
  2630aa528ee7ab0893e57c584d63c3eeb9a35791a2a4b6847556999e42d87d94d70e78a23aa17dcaf3921db2882ae6bd
  ab880ef671442ab4e9541e8a926ed0c13632b0af51b0d2a2be10557beb514fbb605c0770f9cfb962efca37cfa3bfe46c
  630a1786dafc6c9fda8d9070480179211823acf7bc37121bccbf06f48dddb19ef62727a5021503a70d7535719168ad0d
  0b3b0f903b1f097157dc9211d9895aa1ba9827a699c019117818ead2c7015cf082b27f4ba64ecabbb4fc6802e0ff6135
  b947cd9a80b1d99515948e03d6d712674e855367edb5530345980fb92dda816317be4bef6d5bff3c137bc9cd78de13cf
  f4aa86f4b8f3f4e4a7ee829acee070bc232b5d495fe6563f3bcd3ec1cb83606660f2576f656896d7c7bf143034d949df
  d3f19f8fe635ed24a70a97d36cc585341a14beeb6803df9c574dcc2d5aa6e20b557fbe5c688ed7c765b4b5d2d6d740d0
  32064b52d448002394d8e7cf6ced3b27caa2cf57d7d11b7354b84ffabc816a9b194b59aba8aecfa31af7291a808e1ad9
  51b5bf88fdb35e077ebe7c4ed4eaff4593ff2f95d461aa060189b8c89f1a066396d951872a412f09d32da0e7b729ad9a
  48f458df340460a90ca27ccd1e38f5e9d15cba50ac7d833cfc6db62ae8239ee004a93a6e058a2f53f020ee8008be0fe6
  d96b75e45f0716cca87d9c7635e92b62a5390ca91e1b84c846de9c2eec03aead06a3d499ee1defab3d012bdce01aa164
  9b9e0fe8a8555e7cff7b8520d78bfcad8d04f5d5b5c717d5b6a895a48a1c6f9587d24dcd594aa472101cb86e0d64bc33
  bdc7d0e12a1268e36890fa9f43679e05b8daf4cb6f1e06245489f2ed5c3dce0772ab9dce9513fc2824de575430289987
  2c122dfe86a735cee8eb1a2ea3f556250f48cd4324de537141abdbdff32e23dd3b765d9c34ebedd19a07b0db9c5bf2e6
  a72756e59d65b5e1d7440f8130946b00a5b5809eff93e625c44450fe1bcc2c1ce224a283eba8f8e82f1a5c4a333862f1
  ef65fea21e914b07d086e513e7a0b5ba9fd6767290ad029667ba57506ec5b5e1ff03f7d50ca3bb4dc7ad1368221f93a7
  089f06d81ed294cfca55f731781f43379c87e3a36fe697991cadbd31c3afd8248a9abe987df5308984cbb3c6ac1f935b
  10a2ca6cb7d491ea0c8f3531437962e6cf91ef5db9b692bd691069c8c4e18281791ec36787fb7af91bf4e90925899f3c
  83f187178abe305841475e3bc6a8b51228db57a0bbcfab986a05a5c4d7b19d8b27bf836e8c403c7ae5502e3ef65dbb99
  ae34c98105d194f78085f7ddf32d2e159ce000270292e6348ddf25aa1148b7cf0ef7beabaa2af9194666d19942624c71
  bcdc530a72621984d9e20f6eece9ac64b51206bc35d3baa8c65bb55592773e9ae01f1356a2cca692f200686f3a37e81b
  46773ffaa6c1c984fed71e01e8f57b141e1c7cdbc7f8b3e7dd0b38e057636c2d356ba50347c9f8edd105113c136cc294
  329175ae5592974e8578da6d8891fef1
```

### Body

An encrypted piece of kind `key slot`, encrypted with the summary key. It contains one JSON object.

| Field | Meaning |
|---|---|
| `contentVersion` | 1. It goes up with every [change of the format](#changing-the-format). A program that knows the format version can read and check a journal with any content version, but may not understand the `content` of its records |
| `oldestAppVersion` | The oldest version of Deer Dairy that can open this content version |
| `recoveryPublicKey` | The [public key](#the-key-pair) made from the recovery key, in hex. Missing if there is no recovery key |

```text
key slot body = {"contentVersion":1,"oldestAppVersion":"1.0.0"}
encrypted key slot body = 707172737475767778797a7b1e12f6b0af7ed01743428b73205f729963a083d82e4419972bfa4b981876f8dc76fe18fe
  f3fab1175134164a0180301a52552eea64166532b19dd70dbd5794
```

## Records

Each row of `records` has a random 16-byte identifier, and an encrypted piece of kind `record`, encrypted with the record key.

| Field | Meaning |
|---|---|
| `version` | The number of the [save](#versions) that wrote the record |
| `type` | `record`. The records of [files](#attachments) have other types |
| `description` | A short label. Its [group](#groups) has a copy, so that a damaged record can still be named. It can be empty |
| `content` | Any JSON value. What the app writes depends on the content version, and is [described below](#content-of-the-records) |

```text
record = {"version":3,"type":"record","description":"2026-12-24","content":{"text":"A quiet day."}}
encrypted record = 303132333435363738393a3b07902763bd50b724dbd90f2b7eeeadc33fba6aee4a724dc2cdfd5a80b1c4aa36a190cb57
  a98966a2c8cbce026ceb32b5de4ce010c1731b61e566e3ceba4b351a49caa5b413e800bd1df6f50f45e5ad6792230d9f
  d1120b148b4bd24ee7acadca819c30bf869e251fc1de
```

### Content of the records

This section describes content version 1. If a journal has a higher one, the app refuses to open it and changes nothing. The content is an object, and its field `kind` says what it is. The app ignores a record that has no known `kind`, or whose fields make no sense, and never changes it. A `settings` record is the exception: only the values that make no sense are ignored, and they are replaced when a setting is changed. A `last backup` record that makes no sense is ignored too, but the next backup replaces it. The [sample journal](format/sample-journals/1) has some of these too.

| `kind` | `description` | What it is |
|---|---|---|
| `entry` | The entry date | One piece of the journal, with its text, tags and attachments |
| `past version` | `past version` | What an entry contained before an editing session, or before an older text was restored. It can also be a text from a browser tab that was out of date |
| `tag` | `tag` | The name and look of one tag |
| `settings` | `settings` | The settings that are kept in the journal. There is at most one such record, with a random identifier like any other. It does not exist until a setting is changed |
| `last backup` | `last backup` | When the last good backup was made. There is at most one such record, with a random identifier like any other. It does not exist until the first backup |

Dates are written as `2026-12-24`. Times are RFC 3339 times with their offset from UTC.

Both an `entry` and a `past version` have these fields:

| Field | Meaning |
|---|---|
| `text` | The text, exactly as it was written. Line ends can be of any kind. It can be empty if there are tags or attachments. An image in it has the address `attachments/<identifier>.<extension>`, with an identifier from `attachments`. The extension only helps people who read the text. The type of the file is in the attachment's [record](#attachments) |
| `dialect` | How to read the text. It is always `commonmark-0.31.2+strikethrough+tasklist`: Markdown as in CommonMark 0.31.2, with strikethrough and task lists as in GitHub Flavored Markdown |
| `tags` | A list with the identifiers of the [tags](#tags), in hex. The list can include deleted tags, which the app does not show, and identifiers without a `tag` record, which you can ignore |
| `attachments` | A list with the identifiers of the [attachments](#attachments), in hex. An identifier without a record belongs to a deleted attachment. Either a repair deleted it because it was damaged, or the app deleted it because nothing used it, before its image was pasted into this text |
| `edited` | When this content was last changed. The offset is that of the place where the writer was |
| `writerNotTold` | `true` if this text was written in a browser tab that was out of date, and the app has not told the writer yet where it kept the text. Otherwise missing |

An `entry` also has these fields:

| Field | Meaning |
|---|---|
| `date` | The entry date: the day that the entry belongs to. The writer chooses it, and it can differ from the day in `created` |
| `created` | When the entry was created. The offset is that of the place where the writer was. Entries of the same day are shown in this order |
| `deleted` | When the entry was moved to Recently deleted. Missing if it is not there |
| `deletedWithTag` | `true` if the entry had nothing but tags, and is in Recently deleted because the last of them was deleted. The entry is restored when one of its tags is restored. Otherwise missing |

A `past version` also has these fields:

| Field | Meaning |
|---|---|
| `entry` | The identifier of the entry, in hex |
| `kept` | When this became a past version. If it is the same moment as `edited`, the text was never the current text of the entry: it was written in a browser tab that was out of date |

The app removes a deleted entry or a past version when it opens the journal at least 30 days after `deleted` or `kept`. A deleted entry stays until all its past versions can be removed too. A deleted entry or past version with `writerNotTold` stays until the writer has been told where the text is. Nothing is removed while the journal is damaged.

```text
content of a past version = {"kind":"past version","entry":"202122232425262728292a2b2c2d2e2f","kep
  t":"2026-12-25T02:16:00Z","text":"A quiet day.","dialect":"commonmark-0.31.2+strikethrough+taskl
  ist","tags":[],"attachments":[],"edited":"2026-12-24T21:15:00-05:00"}
content of a past version from an out-of-date tab = {"kind":"past version","entry":"20212223242526
  2728292a2b2c2d2e2f","kept":"2026-12-25T02:17:00Z","text":"A quiet day at home.","dialect":"commo
  nmark-0.31.2+strikethrough+tasklist","tags":[],"attachments":[],"edited":"2026-12-24T21:17:00-05
  :00","writerNotTold":true}
content of a deleted entry = {"kind":"entry","date":"2026-12-24","created":"2026-12-24T21:15:00-05
  :00","text":"A quiet day at the lake.","dialect":"commonmark-0.31.2+strikethrough+tasklist","tag
  s":[],"attachments":[],"edited":"2026-12-24T21:16:00-05:00","deleted":"2026-12-25T02:18:00Z"}
content of an entry that was deleted with its tag = {"kind":"entry","date":"2026-12-25","created"
  :"2026-12-24T21:20:00-05:00","text":"","dialect":"commonmark-0.31.2+strikethrough+tasklist","tag
  s":["303132333435363738393a3b3c3d3e3f"],"attachments":[],"edited":"2026-12-24T21:20:00-05:00","d
  eleted":"2026-12-25T02:22:00Z","deletedWithTag":true}
```

#### Tags

A `tag` has these fields:

| Field | Meaning |
|---|---|
| `name` | The name. It has up to 50 characters as a person counts them. Two tags that are not deleted never have the same name, or names that differ only in capitals |
| `color` | `red`, `orange`, `yellow`, `lime`, `green`, `teal`, `sky`, `blue`, `indigo`, `purple`, `pink` or `brown`. Missing if the tag has no color |
| `emoji` | One emoji. Missing if the tag has none |
| `deleted` | When the tag was moved to Recently deleted. Missing if it is not there |

If a tag was merged into another one, it is in Recently deleted, and the entries and past versions that had it have the identifiers of both tags.

The app removes a deleted tag from everything that has it, and then its record, when it opens the journal at least 30 days after `deleted`. The tag stays as long as a deleted entry or a past version has nothing but this tag.

```text
content of a deleted tag = {"kind":"tag","name":"Lake","color":"blue","emoji":"🦌","deleted":"2026
  -12-25T02:22:00Z"}
```

#### Settings

A `settings` record has these fields:

| Field | Meaning |
|---|---|
| `lockAfterMinutes` | How many minutes the journal stays open while the writer does nothing: 5, 10, 30 or 60. The default is 10 |
| `interfaceFont` | The font of everything except the text of entries: `automatic` (the usual font of the operating system), `humanist` (a sans-serif font whose shapes come from handwriting), `serif`, `old-style` (a serif font like those of old books) or `monospace`. The default is `automatic` |
| `writingFont` | The font of the text of entries, with the same choices |
| `interfaceTextSize` | The text size of everything except the text of entries: `small`, `normal`, `large` or `very large`. The default is `normal` |
| `writingTextSize` | The text size of entries, with the same choices |
| `firstDayOfWeek` | The first day of the week in the calendar: `automatic` (as usual in the region that is set in the browser) or `monday` to `sunday`. The default is `automatic` |
| `spellChecker` | Whether the browser checks the spelling of entries. The default is `false` |
| `shortcuts` | Whether single keys, such as N for a new entry, work while the writer is not typing. The default is `true` |

If a value is missing or not valid, the app uses the default for that setting alone.

```text
content of a settings record = {"kind":"settings","lockAfterMinutes":60,"interfaceFont":"humanist"
  ,"writingFont":"old-style","interfaceTextSize":"large","writingTextSize":"very large","firstDayO
  fWeek":"monday","spellChecker":true,"shortcuts":false}
```

#### Last backup

A `last backup` record has this field:

| Field | Meaning |
|---|---|
| `made` | When the app started to make the last good backup, which is one that it has read back without finding damage. The time is in UTC. Saving this record does not change `lastChange` in [`top`](#top) |

```text
content of a last backup record = {"kind":"last backup","made":"2026-12-25T02:30:00Z"}
```

## Attachments

Each attachment is a file of its own in the folder `attachments`. Files that the app makes from attachments, such as thumbnails, are stored in the same way. Each of these files has a row in `records`, which is encrypted like the others and has the same fields, but another `type`:

| `type` | Meaning |
|---|---|
| `file` | An attachment |
| `replaceable file` | A file that can be made again, such as a thumbnail. The journal is still complete if this file or its record is damaged or missing |

The `description` of an attachment's record is its original name. That of a thumbnail's record is the identifier of the image's record, in hex. The [group](#groups) has a copy of it, so the app knows which image a damaged thumbnail belongs to. The `name` of a thumbnail is empty.

The app deletes an attachment that no entry or past version uses, not even a deleted entry, when it opens the journal, or before the older backups are deleted. It does not do this while the journal is damaged, or for 30 days after a repair, unless the copy from before the repair is deleted sooner. At the same time, it deletes the thumbnails whose image is gone, and any replaceable file that is not a thumbnail. When a thumbnail is made again, the new one has another identifier, and the same save deletes the old one.

The `content` of such a record has these fields:

| Field | Meaning |
|---|---|
| `name` | The original name of the file. It can be empty or unsafe, so do not use it as a path without checking it |
| `type` | The type of the file, such as `image/jpeg`. It can be empty |
| `size` | The size of the original file in bytes |
| `sha256` | SHA-256 of the original file, in hex |
| `file` | The name of the file in `attachments`, which is 16 random bytes in hex |
| `key` | The file key, in hex |

The original file is split into parts of 1 MiB (1,048,576 bytes). Only the last one can be shorter. The number of parts is `size` divided by 1,048,576, rounded up, but an empty file has one empty part. Each part becomes one [encrypted piece](#encrypted-pieces) of kind `file piece`, encrypted with the file key. The file on disk is all the encrypted pieces in order, with nothing in between. Encryption adds 28 bytes to each piece, so the size of the file on disk, in bytes, is `size` + 28 × the number of pieces.

```text
attachment identifier = 20a1a2a3a4a5a6a7a8a9aaabacadaeaf
content = Not really a photo.
attachment record = {"version":3,"type":"file","description":"a photo","content":{"name":"lake.jpg","type":"image/jp
  eg","size":19,"sha256":"e1e898d3a7a6549b6637ce6106732f1366f81be7e7a09b79128e33706eb83a98","file"
  :"c0c1c2c3c4c5c6c7c8c9cacbcccdcecf","key":"e0e1e2e3e4e5e6e7e8e9eaebecedeeeff0f1f2f3f4f5f6f7f8f9f
  afbfcfdfeff"}}
encrypted attachment record = b0b1b2b3b4b5b6b7b8b9babbafe3eb3e4c64d0f53546dadc277776d108a95a418c20eb7731ae8ed471d591dc865ba686
  9d5f1d5ad817717a5920be24fe4c71578041a5c44653a55893f0cbe5c923dd2999e68ed5942af78676d9de9d8917d8bb
  8b49701f1b51e5c135a5bda6c66c7e500acdd8286413f1e41e23946f2cce9c5e96e38ae67ea5537d825e32d62437b844
  e86629ddc9c86bf22b3ed2c9af9ca0f07b4070589a36a1e38525402429487727289bf54a790b9fd4b43449e69e7375f0
  f9e1490b687d33740d165ed4ad73209796bcf6b98b02cd461a5ec5157455b6bfab16805da111d27af888080aa6652819
  b9df9bcd2701562646de7a6e02b7da286941748352fb3c023fca063c59ad22a3ce2a44dc74997236ff5cc8223ee0b60a
  a805edd5459310177a518485711f0177d3092f684a43cc4d100cf06894bdab76874ce83726fac2997ca6
associated data of piece 0 of 1 = 000000000000000a66696c65207069656365000000000000001020a1a2a3a4a5a6a7a8a9aaabacadaeaf000000000000
  0008000000000000000000000000000000080000000000000001
file on disk = d0d1d2d3d4d5d6d7d8d9dadb47a35da1647c357a12233be4709d2190c48d6b7e52b1f3cd7e8c3e3941616eefa5c95f
```

A file in `attachments` never changes. If an attachment is replaced, the new file has another name and another key.

The folder can contain files that no record refers to, for example because a save was interrupted, or because the file was still being read when it was deleted. They are not part of the journal. Neither are files whose name ends in `.tmp`, which can be incomplete.

## Backups

A backup is a complete copy of a journal at one moment, which can be read like any other journal. All backups of a journal are in one folder, which is named after the [identifier of the journal](#header):

| Name | Contents |
|---|---|
| `2026-12-26T14-25-03Z.db` | The database of the backup that was made at that time, in UTC |
| `2026-12-26T14-25-03Z.files` | The list of the files that this backup uses |
| `attachments` | The [files](#attachments) of all these backups |

The list is not encrypted. It has the name of each file on a line of its own, in ascending order. The last line is `sha256`, a space and the SHA-256 of all lines before it, in hex. Each line ends with the byte `0a`. The list can leave out thumbnails that were damaged or missing in the journal.

```text
list without files =
  sha256 e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855
```

A backup without its files is not complete, so the app writes the files first, then the list, and gives the database its name last. When it deletes a backup, it deletes the database first and the files last. A list without a database therefore belongs to a backup that is not complete yet or was deleted. The app deletes a file only if no list names it and there is an undamaged list for every database. It deletes none while the name of a database or a list has another ending, such as `.db.icloud`, because some sync services rename a file whose content is only online. A file whose name ends in `.tmp` can be incomplete.

## Changing the passphrase or recovery key

A change of the passphrase or recovery key makes a new master key. Everything in the database is encrypted again with the keys made from it, and nothing encrypted with the old keys stays in the database file, not even in unused space. The files in `attachments` stay the same. The old master key is not kept. Copies of the journal from before the change, such as backups, still have it, and open only with the passphrase or recovery key from that time.

## Protected summary

The protected summary lists every record. It shows when a record is missing or was replaced with an older one, which the record itself cannot show. Its pieces are encrypted with the summary key.

### Groups

`groups` has 256 rows, numbered 0 to 255. Each lists the records whose identifier has that number as its first byte, and is an encrypted piece of kind `group`.

| Field | Meaning |
|---|---|
| `version` | The number of the save that last changed the group |
| `items` | One object for each record, sorted by identifier. `id` is the identifier in hex. `version`, `type` and `description` are the same as in the record |

A repair can rebuild a group from its records. A damaged record that is left in the journal then has `version` 0 in the group. No record has that version itself, so the two never match. Its `type` and `description` are empty if they are unknown.

```text
group 32 = {"version":3,"items":[{"id":"202122232425262728292a2b2c2d2e2f","version":3,"type":"record","desc
  ription":"2026-12-24"},{"id":"20a1a2a3a4a5a6a7a8a9aaabacadaeaf","version":3,"type":"file","descr
  iption":"a photo"}]}
encrypted group 32 = 808182838485868788898a8ba32bb136bbac069155ccd2fe02136e053ef409d885b257f34fcb6bff3678e721583847f0
  6688cc5edf69b55e40074293544536a4dc86d6353955a12a0e44576e767d8f2ff668e9851144056b0ea98fce0946ba48
  2f9b44b6601e51c856158d180e63936b3196e2b6ce7f2bddfc997c089e9ca94f9b720a5367e443f3a4a30a45f568a308
  7f8ad356438b327912bc05f24d177a4223c77073d308c8bd6f8fa02db44553aff7dfe61be959b5ff5c27e34d2f50262f
  dc390c514fe2f521b54c12c688d7fb006eb742dee060acd78e6a56c5060c3beaf99b50a0cd2c2579f9093d63a1c0af34
```

### Top

`top` has one row, an encrypted piece of kind `top`.

| Field | Meaning |
|---|---|
| `version` | The number of the last save |
| `groups` | The `version` of each group, from group 0 to group 255 |
| `lastChange` | When the person who writes the journal last changed something, as an RFC 3339 time with its offset from UTC. Missing if a repair could not recover it and nothing has been changed since |
| `keySlots` | The `checksum` column of the key slots, in hex. It is the same in both |

```text
top = {"version":3,"groups":[2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,3,2,2,2,2
  ,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2
  ,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2
  ,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2
  ,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2
  ,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2],"lastChange":"2026-12-24T21:15:00-05:00"
  ,"keySlots":"f9ec8f9591237d0d146da0e4fa3789977616784c6f75d9d8b4781b124745f625"}
encrypted top = 909192939495969798999a9b49de1ead89488edbe2e3bbc84123ecd2e8b4e1314ae175c050fa631a6b865430a0a03f35
  22bff69ac83f25c9220d4ffd09e9a69c3970c1e66681aaf3291d37873fe8bba0509036c554d488aaeb5457e48a427f3e
  34f882e45b45ea5bf521c4f7aab32854b18191d17c6dbf24505d489e709eb9568ce363924ebe75048b6f5ee82f0c7671
  9ac335c385d2c8b8651dabda10bb7a217e9cce250d435723b90a721aba69938a976eb02fbe6a98b81494c79d3c8126fb
  2e2334dc4b683fc1030a5547ea60ae252e6362ee2433871eee210cfb5c087282d32e703857f6f8d6f58f58a97a321feb
  7dd56757950bdde754aa288d8da291a467f39215b365b1d573dc79f188bbfedd1b4f85be6d4f4249b600cc0c8143182c
  5ae96fd0b58ca952bb8e6634249ea739e64993b2b7389c48a543ed280c391e08cdd7023d66088793ee8c320c5faca1a5
  ae2084d4f8fa5d5b05b767295dd93e5a64534a4075820c4674291ec917b96eb63d0d42bb4e8a0bf98df4fd84112f58a6
  cce08c86dca4c4a443ef4eb52e2af4d1a5afdfc3e897d429cc426eae30cb49e547f21e78e73ba86b92fab76b38f5b546
  27de4eba11cb8c0655b48e69271aee3fc6c2fccad3ad5163971ddb45e6819b5345eabc72dec118e5abf1017b780fc34c
  5e0558afdeb828872018ce7cb6e334dfeeadf5fff9e6a6f430cba30813dc655393937c5aec814a329e31523ae1fd7b2b
  57d4374b3bb77dcf7f1b38ba87d625b83709c831b9f02256eea8b3ef2fe37e96b933315a26c63a8b73d75fd529e18720
  199b9340342c9825896742d6c74c42417ce0423d168978a88f9d3edd822c7a7be02ba58337bc28f2a3697b1d58935f6e
  010890587d27844038e558b15803977aa646feb41075a8fbe8ff5d6072c254149b5dfa890d13f4179de5f4c32e67a51d
  ea74ce272228c79dce1bba
```

### Versions

Every save has a number. Creating a journal is save number 1. Each later save adds a random step between 1 and 2^24 (16,777,216) to the last number. The examples use 1, 2 and 3 to stay short.

A save gives its number to `top` and to every record and group it writes. When a save writes or deletes a record, it also writes the record's group and `top`, in the same transaction. A change of the passphrase or recovery key writes everything, but gives its number only to `top` and all groups. The records keep their versions, because their content stays the same.

All numbers stay below 2^53, because many JSON readers are not exact above that. This is enough for about a billion saves.

## Reading a journal

1. Read both key slots, and ignore one that is [damaged](#key-slots). Stop if `formatVersion` is higher than 1. Later formats can have other settings, so check this before the settings.
2. Decrypt the master key with the passphrase or the recovery key. If the two key slots differ, try both, because one could be from an older copy of the journal. If neither gives a master key, the passphrase or recovery key is wrong.
3. Derive the record key and the summary key, and decrypt the body and `top`. The `keySlots` in `top` must be the checksum of the key slot you used. If you used the recovery key, the public key made from it must be the same as `recoveryPublicKey` in the body. If anything in this step fails, go back to step 2 with the other key slot. If neither key slot fits, the journal is damaged.
4. Decrypt all 256 groups. The version of each must be the one in `top`.
5. Decrypt all records. For each item of a group, there must be a record with the same identifier and version. A record that no group lists is always a sign of damage.
6. For each record of a file, decrypt all pieces of that file. The file on disk must have the [right size](#attachments), and the decrypted pieces together must have the checksum in the record.

If a `replaceable file` or its record is missing, or fails a check in step 5 or 6, the journal is still complete. Leave the file out and continue. The `type` in the group shows which records these are, even if the record itself cannot be decrypted.

If all other checks pass, nothing in the key slot you used, the protected summary, the records or the files was changed, removed, added or replaced with an older version since the last save. Files in `attachments` that no record refers to do not count. Only an older copy of the whole journal cannot be noticed, because it was correct at the time.

## Rescuing a damaged journal

If something does not match, each piece that can be decrypted is still genuine, but it could be an old one. Start with any master key that decrypts the body of a key slot, even if `top` cannot be decrypted. If SQLite cannot read a table, try the `.recover` command of SQLite's command-line program on a copy of the database.

The versions show which pieces are older:

- If the two key slots give different master keys, one of them is from before a change of the passphrase or recovery key. Use the one that decrypts the piece with the highest version.
- `top` is older if a group or record has a higher version than `top`. If `top` cannot be decrypted, leave out the comparisons with it below.
- A group is older if its version differs from the one `top` lists for it and is not higher than the version of `top` itself. It is also older if one of its records was saved after it.
- A record was saved after its group if its version is higher than the version of the group. But if `top` lists the group with exactly the version it has, the record's version must also be higher than the version of `top`.

This tells you which records to use:

- If a group cannot be decrypted, use all of its records that can be.
- Use every record that was saved after its group.
- Any other record must have the version that its group lists. If not, it is older. If the group does not list it at all, it was deleted.

If `top` or a group is damaged or older, a record can be missing or older without any sign of it.

A damaged file affects nothing else. Those of its pieces that can be decrypted are genuine.

## Choosing version numbers

Only a program that writes journals needs this section.

The [steps from one version to the next](#versions) are random because two saves can start from the same number. This happens if a backup is restored while the original is still used somewhere, or if a save fails and is tried again. If every step were 1, both saves would have the same number, and nobody would notice if a piece from one replaced a piece from the other. With random steps, the chance that two such pieces have the same number is at most 1 in 16 million.

If `top` was missing, damaged or older than another piece, nobody knows the number of the last save. A repair then starts from the highest version in any piece that can be decrypted, plus 2^40, and adds its random step to that. Its number is then higher than those of the lost saves, so none of their pieces can look newer.

## Changing the format

Only the developers of Deer Dairy need this section. Every change to what a journal stores is a change of the format: adding, renaming or removing a field, adding a kind of record, or giving a value a new meaning. It takes these steps:

1. Raise `ContentVersion` in `internal/journal`, and set the oldest app version that can open it.
2. If a program that knows only the current format could no longer read and check the journal, raise `formatVersion` in `internal/securestore` too. An example is a new column in the key slots.
3. Write the upgrade step that turns a journal with the previous content version into one with the new version: see "Upgrades" in the [spec](spec.md#upgrades).
4. Update this document.
5. Add the change to the sample in `internal/samplejournal`, and run `go run ./internal/samplejournal`. This makes a new folder in `format/sample-journals`. Put a `fields.json` with the new fields into it.

Never change the samples of earlier versions. They show that journals from that time can still be upgraded. The tests fail if the app stores fields other than those in the newest `fields.json`, if the sample next to it does not have all of them, or if the name of its folder is not the current content version.
