# Journal format

This document describes the exact bytes of a Deer Dairy journal, so that anyone can write a program that reads one with its passphrase or recovery key.

All the cryptography is standard. Python's `cryptography` package, version 51 or later, has everything you need. The values in the examples were made with it, not with Deer Dairy, and the app is tested against them.

- ‖ joins bytes. Text is UTF-8. Numbers are written with the most significant byte first.
- Examples show bytes in hex. Indented lines continue the line above.

## Keys

| Key | Where it comes from | What it encrypts |
|---|---|---|
| Master key | 32 random bytes | Nothing directly |
| Record key, summary key | [Derived from the master key](#keys-made-from-the-master-key) | Records, and the summary of them |
| Passphrase key | [Argon2id](#passphrase-key) | The master key |
| Recovery key pair | [The recovery key](#recovery-key) | The master key |

To open a journal, use the passphrase or the recovery key to [unlock the master key](#locked-master-key), then derive the other keys from it.

## Encrypted pieces

Every encrypted piece is AES-256-GCM with a random 12-byte nonce, stored as nonce ‖ ciphertext ‖ 16-byte authentication tag. The only exception is the master key [locked with the public key](#with-the-recovery-key).

### Associated data

The associated data of a piece says what it is and where it belongs, so that a piece moved to another place cannot be decrypted. It is a list of fields: the kind first, then the fields in the table. Each field, including the kind, is written as its length (an 8-byte number), followed by the field itself.

| Kind | Fields after the kind |
|---|---|
| `record` | The record's 16-byte identifier |
| `group` | The group's number, one byte |
| `top` | None |
| `master key by passphrase` | The header |
| `master key by recovery key` | The header |

For a record, for group 7 and for `top`:

```text
record identifier = 202122232425262728292a2b2c2d2e2f
record = 00000000000000067265636f72640000000000000010202122232425262728292a2b2c2d2e2f
group = 000000000000000567726f7570000000000000000107
top = 0000000000000003746f70
```

The text "A quiet day.", stored as the record above and encrypted with the record key from the [next section](#keys-made-from-the-master-key):

```text
encrypted piece = 303132333435363738393a3b3d922073a646aa6bd19a4c36f9b1109c4398de15bbd27e5bc24e682c
```

## Keys made from the master key

Each key is 32 bytes of HKDF-SHA-256 output, with the master key as input, no salt, and one of these texts as `info`:

| Key | `info` |
|---|---|
| Record key | `deerdairy/v1/records` |
| Summary key, for groups and `top` | `deerdairy/v1/summary` |

```text
master key = 000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f
record key = bb119c39d3495081c453e8a8b1b50cacd89b962ef16fb6a9f139c5c8c763be53
summary key = 6e2664e71af0fc03eedb66114307f1f3c84bab87173e5b30e7b435791e9db6ba
```

## Passphrase key

1. Normalize the passphrase to Unicode NFC, because the same letter can be typed in different forms.
2. Run Argon2id version 1.3 (0x13) on it with the salt and settings from the [header](#locked-master-key), and without a secret or associated data, to get 32 bytes.

| Setting | New journals | Accepted |
|---|---|---|
| Salt | 16 random bytes | 16 bytes |
| Memory, in KiB | 262144 (256 MiB) | 262144 to 1048576 |
| Passes | 3 | 3 to 12 |
| Threads (lanes) | 4 | 4 to 16 |

Deer Dairy refuses other settings. Weaker ones would make the passphrase easier to guess, and stronger ones would let a changed file use up the computer's memory.

With the settings of new journals:

```text
passphrase = crème brûlée at ½ past 7
salt = 404142434445464748494a4b4c4d4e4f
passphrase key = 0a17fad00a786de2eb55adec42efbf2b4768cf24d5504d73a4a433db0de0f5e7
```

## Recovery key

### The code

The recovery key is 16 random bytes, written as 28 characters in seven groups of four. The characters are 0 to 9 and A to Z without I, L, O and U. This alphabet is known as Crockford's Base32.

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

## Locked master key

The master key is stored in two forms, one for each secret. The header is the unencrypted text stored with them. Both forms authenticate its exact bytes, so if it changes, neither can be unlocked. The examples use a made-up header and the keys from the examples above.

### With the passphrase

An [encrypted piece](#encrypted-pieces) of kind `master key by passphrase`, containing the 32 bytes of the master key and encrypted with the passphrase key.

```text
header = {"example":true}
locked with the passphrase key = 505152535455565758595a5bb1ea4a911439b301a2358bd16e26684e5523a096e8f6864615563ba9865eb280b76f769e
  5778ed5dd5901be53622e3ed
```

### With the recovery key

The master key is encrypted with HPKE (RFC 9180) to the public key, so locking it does not need the recovery key itself:

- KEM 0x647A (ML-KEM-768 with X25519), KDF 0x0001 (HKDF-SHA-256) and AEAD 0x0002 (AES-256-GCM)
- Base mode, one message, and no associated data
- `info` is built in the same way as [associated data](#associated-data), with the kind `master key by recovery key`

It is stored as the encapsulated key (1,120 bytes) ‖ ciphertext (32 bytes) ‖ authentication tag (16 bytes).

```text
locked with the public key = eebcbc102533e1a8e8aba297eadece2b2f5a46235acb251efc268656e3537c1ac5d4bdee1195d0d084b16d4e16e0ad1c
  ddae56006aefff093e6c532a629ad09df73db2096536bbc5934802fcaf6dbbe24876d156775b24519b59c87c1b48cf06
  6da6acf15520838281345b0e4b5555a6b1a45cb91b9c9c8387dcacbe3e89b9debc6be29d33e4d9aef6c464578e5a1ee8
  1ba8593be901d1c485a4b7e06f5284cb0b3158404c55a8d370294e142a5d4efb17f24c51b28494863f28b61a0c9b9936
  5d126485ebb1934f05ee3d43f2c9404ec2a230c585ee7626648a5c56f7bc700a798840c2eec16f0bdd442d38079110fc
  fb88b00f76def4783395afd5cf5c7b69a40f287c515470316d2707b8e3b8a77ec95cace7ac093a2d1074365615c1d31a
  c1408ede0c12aa385752b7d7022894445db24f581034e61d09a05a68cc9a2595373b209f50b0713cdca870425dd53d39
  b1a8b42570cff779fa25446f43ab68b23082efdff694069a5e9f0e226a12d1bf407cb242486b007911b60f4ec429747c
  444b78b09f8838d84282710f10a013fda9bce6c5b56151f40722a989d1161a5a411e45972bf02b36518968250246f5b9
  a10d5c422d6b819ed052ca347b2bd92a28d52b236978a55d699a8dbdc7201446ea0b172178e2f9ae2fe8a97d58225f28
  36d0c5843f7d17f429dfe5b746a33b5c95c9e5e7a9a41d2c485689e7905df5aadb0a5b64ae02ccdcd9a46b218123fddf
  b9b2438fff29cbdc2c13ddf83a0cac0a0d8a751b4ddcacc63157eb39423df117c98f4ef6d0999ace4ea979f2ec1b7d4d
  346c4b0d29c349d6905c4d8c4a7e5297aceeb396b3e90e3aa83e7de9b1c0fb393fd41017b7315d4561e3740267f56ae0
  eccf48543446d6beb302f1cad7b74e6dbd5690ff69515d70cf58f951efc63fc0612022865c3f5627e9ace38a3eaec15a
  f33aef0891c1ec7e36bbfb45daf02186771f876f22cd108a5023f216286ffeb669e1306b296db40280e3a55d03224632
  ca745297068ef9e9bf208e99564c2841220e68fb7770517bf68c649849e863dbed6daf60eefceed4b6cc9c8901f025c7
  62c567f713dab5f0cdf87423ba816289c336b9de2c4c679df6f1b0ad4259d50664ea01348f340e93945f5ede3c076684
  167016f13739df8ea12a987ea730b7022feeedc0a26675bcca81a836ea209a359547fed4934a5b1b49cfa70fd0ea4137
  5dd2acb557b3edd2a07a1e6a3dd17e7ec2284cdd0a8bb989a0fed7a55c1a6a305267932a2ec7d3431276a6099e047836
  0be34115333598bfb37688e67519152a6525cfcf9b69077e067ca08977b117d217cf4f429072e519f5228658ae4fd084
  6444e3f895683d3ec7b4b5128465d10da3473fa8f455b78051ba409ca0a1f0b17632fff010005674ca22e72985f0dcfb
  475cf636fe730b6011baf32d213bb096a8943a827a32cec53fef5777c7ccd79e3800a6fc18cfacbd37be42521fbbf7f4
  d39f9bbcb3ff833fc3c236f9c688c144a300494eaa7cb3336d035bbb677545f6744d589033486d5c0b1f8ab1f733fdb0
  584f54a91f950bd66923a7d7b3ee86414cbd4b9f0c09f4531893a364862f4b966cab00332c9b44fbc39c5f98f916e067
  b8577dc707308400db4e28612d08e994
```
