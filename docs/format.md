# Journal format

This document describes the exact bytes of a Deer Dairy journal, so that anyone can write a program that reads one with its passphrase or recovery key. It describes format version 1.

All the cryptography is standard. Python's `cryptography` package, version 51 or later, has everything you need. The values in the examples were made with it, not with Deer Dairy, and the app is tested against them.

- ‖ joins bytes. Text is UTF-8. Binary numbers are written with the most significant byte first.
- Examples show bytes in hex. Long values continue on indented lines. To join them, remove the line breaks and the two spaces after them.

## Files

A journal is an SQLite database, `journal.db`, and a folder, `attachments`, with the [attachments](#attachments) and the files made from them, such as thumbnails. Both the [tables](#database) and the files hold encrypted pieces.

If there is a file `journal.db-journal` next to `journal.db`, a save is running or was interrupted. After an interruption, SQLite needs that file to undo the save, and does so when it opens the database. Close the app first, always copy these two files together, and let SQLite write to the copy.

## Keys

| Key | Where it comes from | What it encrypts |
|---|---|---|
| Master key | 32 random bytes | Nothing directly |
| Record key, summary key | [Derived from the master key](#keys-made-from-the-master-key) | Records, and the [protected summary](#protected-summary) with the body of the key slots |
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
| `master key by recovery key` | The `header` column |

```text
record identifier = 202122232425262728292a2b2c2d2e2f
associated data of the record = 00000000000000067265636f72640000000000000010202122232425262728292a2b2c2d2e2f
associated data of group 32 = 000000000000000567726f7570000000000000000120
associated data of top = 0000000000000003746f70
```

## Keys made from the master key

Each key is 32 bytes of HKDF-SHA-256 output, with the master key as input, no salt, and one of these texts as `info`:

| Key | `info` |
|---|---|
| Record key | `deerdairy/v1/records` |
| Summary key, for groups, `top` and the body of the key slots | `deerdairy/v1/summary` |

```text
master key = 000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f
record key = bb119c39d3495081c453e8a8b1b50cacd89b962ef16fb6a9f139c5c8c763be53
summary key = 6e2664e71af0fc03eedb66114307f1f3c84bab87173e5b30e7b435791e9db6ba
```

## Passphrase key

1. Normalize the passphrase to Unicode NFC, because the same letter can be typed in different forms.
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

1. Calculate the 12-bit check of the 16 bytes: CRC-12/GSM, with polynomial 0xD31, initial value 0, no reflection, and a final XOR with 0xFFF. The check of the text `123456789` is 0xB34.
2. Append the check to the 128 bits, which gives 140 bits.
3. Write every 5 bits as one character, starting with the most significant.

When reading a code, ignore spaces and dashes, accept lowercase, and read O as 0, and I and L as 1. If the check does not match, the code was mistyped. The check notices every mistake in one or two characters, including any two characters that were swapped. Of all other mistakes, about 1 in 4,096 goes unnoticed.

### The key pair

1. The private key is 32 bytes of HKDF-SHA-256 with the 16 bytes as input, no salt, and `deerdairy/v1/recovery-key` as `info`.
2. It is the private key of HPKE's KEM 0x647A, which combines ML-KEM-768 and X25519 and is also called X-Wing. If your library wants two separate keys, take 96 bytes of SHAKE-256 of the private key: the first 64 are the ML-KEM-768 seed, and the last 32 are the X25519 private key.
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

`keys_a` and `keys_b` each hold one row. The two rows are the same, so that the other one can be used if one is damaged.

| Column | Contents |
|---|---|
| `header` | The [header](#header) |
| `by_passphrase` | The master key, [locked with the passphrase](#with-the-passphrase) |
| `by_recovery_key` | The master key, [locked with the public key](#with-the-recovery-key) made from the recovery key, or `NULL` if there is no recovery key |
| `body` | The [body](#body) |
| `checksum` | SHA-256 of the other four columns, in this order. Each is written as its length (an 8-byte number), followed by its bytes |

In the checksum and in associated data, `NULL` is written as a field of length 0.

The checksum shows whether the key slot is damaged or the passphrase is wrong. It does not show that a key slot is genuine, because anyone can calculate it.

If only one key slot is damaged and nothing else is, the app replaces it with the other one when it opens the journal.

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
| `salt`, in hex, `memory`, `passes`, `threads` | The settings for the [passphrase key](#passphrase-key) |

```text
header = {"journal":"606162636465666768696a6b6c6d6e6f","formatVersion":1,"oldestAppVersion":"1.0.0","salt
  ":"404142434445464748494a4b4c4d4e4f","memory":262144,"passes":3,"threads":4}
```

Later formats can have other columns and other header fields. They keep the names `keys_a` and `keys_b`, the header as the first column with `formatVersion` and `oldestAppVersion` in it, and, as the last column, the checksum of all other columns. An older program can therefore always tell that a journal is too new for it.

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
| `contentVersion` | The version of the structure inside the records' `content` |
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
| `type` | `record`. The records of files have [other types](#attachments) |
| `description` | A short text that names the record if it is damaged. It can be empty |
| `content` | Any JSON value. Its structure depends on the content version and is not described here |

```text
record = {"version":2,"type":"record","description":"2026-12-24","content":{"text":"A quiet day."}}
encrypted record = 303132333435363738393a3b07902763bd50b724dbd90f2a7eeeadc33fba6aee4a724dc2cdfd5a80b1c4aa36a190cb57
  a98966a2c8cbce026ceb32b5de4ce010c1731b61e566e3ceba4b351a49caa5b413e800bd1df6f50f45e5ad6792230d9f
  d1120b148b4b8a25355d14a647ebb4ad68196da7b6a4
```

## Attachments

Each attachment is a file of its own in the folder `attachments`. Files that the app makes from attachments, such as thumbnails, are stored in the same way. Each of these files has a row in `records`, which is encrypted like the others and has the same fields, but another `type`:

| `type` | Meaning |
|---|---|
| `file` | An attachment |
| `replaceable file` | A file that can be made again, such as a thumbnail. The journal is still complete if this file or its record is damaged or missing |

The `content` of such a record has these fields:

| Field | Meaning |
|---|---|
| `name` | The original name of the file |
| `type` | The type of the file, such as `image/jpeg` |
| `size` | The size of the original file in bytes |
| `sha256` | SHA-256 of the original file, in hex |
| `file` | The name of the file in `attachments`, which is 16 random bytes in hex |
| `key` | The file key, in hex |

The original file is split into pieces of 1 MiB (1,048,576 bytes). Only the last one can be shorter. An empty file has one empty piece. Each piece becomes an [encrypted piece](#encrypted-pieces) of kind `file piece`, encrypted with the file key. The file on disk is all the encrypted pieces in order, with nothing in between. Encryption adds 28 bytes to each piece.

```text
attachment identifier = 20a1a2a3a4a5a6a7a8a9aaabacadaeaf
content = Not really a photo.
attachment record = {"version":2,"type":"file","description":"a photo","content":{"name":"lake.jpg","type":"image/jp
  eg","size":19,"sha256":"e1e898d3a7a6549b6637ce6106732f1366f81be7e7a09b79128e33706eb83a98","file"
  :"c0c1c2c3c4c5c6c7c8c9cacbcccdcecf","key":"e0e1e2e3e4e5e6e7e8e9eaebecedeeeff0f1f2f3f4f5f6f7f8f9f
  afbfcfdfeff"}}
encrypted attachment record = b0b1b2b3b4b5b6b7b8b9babbafe3eb3e4c64d0f53546dadd277776d108a95a418c20eb7731ae8ed471d591dc865ba686
  9d5f1d5ad817717a5920be24fe4c71578041a5c44653a55893f0cbe5c923dd2999e68ed5942af78676d9de9d8917d8bb
  8b49701f1b51e5c135a5bda6c66c7e500acdd8286413f1e41e23946f2cce9c5e96e38ae67ea5537d825e32d62437b844
  e86629ddc9c86bf22b3ed2c9af9ca0f07b4070589a36a1e38525402429487727289bf54a790b9fd4b43449e69e7375f0
  f9e1490b687d33740d165ed4ad73209796bcf6b98b02cd461a5ec5157455b6bfab16805da111d27af888080aa6652819
  b9df9bcd2701562646de7a6e02b7da286941748352fb3c023fca063c59ad22a3ce2a44dc74997236ff5cc8223ee0b60a
  a805edd5459310177a518485711f0177d3092f684a43cc4d100cd5e9c58dd04ec5b90e8a669c9ca59e8a
associated data of piece 0 of 1 = 000000000000000a66696c65207069656365000000000000001020a1a2a3a4a5a6a7a8a9aaabacadaeaf000000000000
  0008000000000000000000000000000000080000000000000001
file on disk = d0d1d2d3d4d5d6d7d8d9dadb47a35da1647c357a12233be4709d2190c48d6b7e52b1f3cd7e8c3e3941616eefa5c95f
```

A file in `attachments` never changes. If an attachment is replaced, the new file has another name and another key.

The folder can contain files that no record refers to, for example because a save was interrupted, or because the file was still being read when it was deleted. They are not part of the journal. Neither are files whose name ends in `.tmp`, which can be incomplete.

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
group 32 = {"version":2,"items":[{"id":"202122232425262728292a2b2c2d2e2f","version":2,"type":"record","desc
  ription":"2026-12-24"},{"id":"20a1a2a3a4a5a6a7a8a9aaabacadaeaf","version":2,"type":"file","descr
  iption":"a photo"}]}
encrypted group 32 = 808182838485868788898a8ba32bb136bbac069155ccd2ff02136e053ef409d885b257f34fcb6bff3678e721583847f0
  6688cc5edf69b55e40074293544536a4dc86d6353955a12a0e44576e767d8f2ff668e9851145056b0ea98fce0946ba48
  2f9b44b6601e51c856158d180e63936b3196e2b6ce7f2bddfc997c089e9ca94f9b720a5367e443f3a4a30a45f568a308
  7f8ad356438b327912bc05f24d177a4223c77073d308c8bd6f8fa02db44553aff7dfe61be959b4ff5c27e34d2f50262f
  dc390c514fe2f521b54c12c688d7fb006eb742dee060acd78e6a56c5060c3bea5330d4733b0965cea57f64a0b8518639
```

### Top

`top` has one row, an encrypted piece of kind `top`.

| Field | Meaning |
|---|---|
| `version` | The number of the last save |
| `groups` | The `version` of each group, from group 0 to group 255 |
| `lastChange` | When the writer last changed something, as an RFC 3339 time with its offset from UTC. Missing if a repair could not recover it and the writer has changed nothing since |
| `keySlots` | The `checksum` column of the key slots, in hex. It is the same in both |

```text
top = {"version":2,"groups":[1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,2,1,1,1,1
  ,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1
  ,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1
  ,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1
  ,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1
  ,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1],"lastChange":"2026-12-24T21:15:00-05:00"
  ,"keySlots":"f9ec8f9591237d0d146da0e4fa3789977616784c6f75d9d8b4781b124745f625"}
encrypted top = 909192939495969798999a9b49de1ead89488edbe2e3bbc94123ecd2e8b4e1314ae175c350f963196b855433a0a33f36
  22bcf699c83c25ca220e4ffe09eaa69f3973c1e56682aaf0291e37843febbba3509336c654d788a9eb5757e78a417f3d
  34fb82e55b46ea58f522c4f4aab02857b18291d27c6ebf27505e489d709db9558ce063914ebd75078b6c5eeb2f0f7672
  9ac035c085d1c8bb651eabd910b87a227e9fce260d405720b9097219ba6a9389976db02cbe6998bb1497c79e3c8226f8
  2e2034df4b6b3fc203095544ea63ae262e6062ed2430871dee220cf85c0b7281d32d703b57f5f8d5f58c58aa7a311fe8
  7dd667549508dde454a9288e8da191a767f09216b366b1d673df79f288b8fede1b4c85bd6d4c424ab603cc0f8140182f
  5aea6fd3b58fa951bb8d6637249da73ae64a93b1b73b9c4ba540ed2b0c3a1e0bcdd4023e660b8790ee8f320f5fafa1a6
  ae2384d7f8f95d5805b4672a5dda3e5964504a4375810c45742a1eca17ba6eb53d0e42b84e890bfa8df7fd87112c58a5
  cce38c85dca7c4a743ec4eb62e29f4d2a5acdfc0e894d42acc416ead30c849e647f11e7be738a86892f9b76838f6b545
  27dd4eb911c88c0555b78e6a2719ee3cc6c1fcc9d3ae5160971edb46e6829b5045e9bc71dec218e6abf20178780cc34f
  5e0658acdebb2884201bce7fb6e034dceeaef5fcf9e5a6f730c8a30b13df655093907c59ec824a319e325239e1fe7b28
  57d737483bb47dcc7f1838b987d525bb370ac831b9f02256eea8b3ef2fe37e96b933315a26c63a8b73d75fd529e18720
  199b9340342c9825896742d6c74c42417ce0423d168978a88f9d3edd822c7a7be02ba58337bc28f2a3697b1d58935f6e
  010890587d27844038e558b15803977aa646feb41075a8fbe8ff5d6072c254149b5dfa890d13f4179de5f4c93b2b3eda
  5b0c344fc7c3d3ab51cce6
```

### Versions

Creating a journal is save number 1, and every later save adds 1. A save gives its number to `top` and to every record and group it writes. When a save writes or deletes a record, it also writes the record's group and `top`, in the same transaction.

If `top` was missing, damaged or older than another piece, nobody knows the number of the last save. The number of the repair is then the highest version in any piece that can be decrypted, plus 2^32 + 1, so that no number is used twice.

## Reading a journal

1. Read both key slots. Ignore one that does not match its checksum. Stop if `formatVersion` is higher than 1.
2. Unlock the master key with the passphrase or the recovery key. If the two key slots differ, try both, because one could be from an older copy of the journal.
3. Derive the record key and the summary key, and decrypt the body. If you used the recovery key, the public key made from it must be the same as `recoveryPublicKey` in the body.
4. Decrypt `top`. Its `keySlots` must be the checksum of the key slot you used. If not, try the other key slot.
5. Decrypt all 256 groups. The version of each must be the one in `top`.
6. Decrypt all records. For each item of a group, there must be a record with the same identifier and version, and there must be no other records.
7. For each record of a file, decrypt all pieces of that file. The file must have the right size, and the decrypted pieces together must have the checksum in the record.

If all of this is true, nothing except a key slot you ignored was changed, removed, added or replaced with an older version since the last save. Files in `attachments` that no record refers to do not count. Only an older copy of the whole journal cannot be noticed, because it was correct at the time.

If something does not match, each piece that can be decrypted is still genuine, but it could be an old one. The versions show which pieces are older:

- `top` is older if a group or record has a higher version than `top`. If `top` cannot be decrypted, leave out the comparisons with it below.
- A group is older if its version differs from the one `top` lists for it and is not higher than the version of `top` itself. It is also older if one of its records has a higher version than both the group and `top`.
- If a group cannot be decrypted, use all of its records that can be. If a group is older, also use its records that were saved later. Their version is higher than that of the group and, if `top` lists the group with exactly the version it has, also higher than that of `top`.
- Any other record must have the version that its group lists. If not, it is older. If the group does not list it at all, it was deleted.

If `top` or a group is damaged or older, a record can be missing or older without any sign of it.

A damaged file affects nothing else. Those of its pieces that can be decrypted are genuine.
