"""Reads a journal made with Deer Dairy, an app for encrypted journals, and prints it as JSON.

You do not need the app, only the passphrase or the recovery key of the journal.
The document format.md describes the files that this program reads.

It needs Python 3.9 or later, and the Python package cryptography, version 51 or later.
requirements.txt lists the versions it was tested with, for Python 3.11 or later.

Close the app, then run these commands. JOURNAL is the folder that contains journal.db:

    python -m pip install "cryptography>=51"
    python read_journal.py JOURNAL > journal.json
    python read_journal.py --help

What it prints and saves is not encrypted. Anyone who can open those files can read them.
"""

import argparse
import getpass
import hashlib
import json
import math
import os
import shutil
import sqlite3
import sys
import tempfile
import unicodedata
from collections import namedtuple
from contextlib import closing
from pathlib import Path

try:
    from cryptography.exceptions import InvalidTag
    from cryptography.hazmat.primitives import hashes, hpke
    from cryptography.hazmat.primitives.asymmetric.mlkem import MLKEM768PrivateKey
    from cryptography.hazmat.primitives.asymmetric.x25519 import X25519PrivateKey
    from cryptography.hazmat.primitives.ciphers.aead import AESGCM
    from cryptography.hazmat.primitives.kdf.argon2 import Argon2id
    from cryptography.hazmat.primitives.kdf.hkdf import HKDF
except ImportError:
    sys.exit(
        "This program needs the Python package cryptography, version 51 or later. "
        'To install it, run: python -m pip install "cryptography>=51"'
    )

RECOVERY_KEY_CHARACTERS = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
NONCE_SIZE = 12
ENCRYPTION_SIZE = NONCE_SIZE + 16
FILE_PART_SIZE = 1024 * 1024

KeySlot = namedtuple("KeySlot", "header by_passphrase by_recovery_key body checksum")


def damaged(folder, what):
    sys.exit(f"The journal in {folder} is damaged: {what}.")


def warn(message):
    print(f"Warning: {message}", file=sys.stderr)


def with_lengths(*fields):
    return b"".join(len(field).to_bytes(8, "big") + field for field in fields)


def decrypt(key, piece, *associated_fields):
    """Returns None if the key is wrong, or the piece is missing, damaged or from elsewhere."""
    # Damage in the database can also change the type of a value.
    if not isinstance(piece, bytes) or len(piece) < ENCRYPTION_SIZE:
        return None
    nonce, ciphertext = piece[:NONCE_SIZE], piece[NONCE_SIZE:]
    try:
        return AESGCM(key).decrypt(nonce, ciphertext, with_lengths(*associated_fields))
    except InvalidTag:
        return None


def decrypt_json(key, piece, *associated_fields):
    decrypted = decrypt(key, piece, *associated_fields)
    return None if decrypted is None else json.loads(decrypted)


def derive_key(source, info):
    return HKDF(hashes.SHA256(), length=32, salt=None, info=info).derive(source)


def summary_key(master_key):
    return derive_key(master_key, b"deerdairy/v1/summary")


def decrypt_body(slot, master_key):
    fields = (b"key slot", slot.header, slot.by_passphrase, slot.by_recovery_key)
    return decrypt_json(summary_key(master_key), slot.body, *fields)


def unlock_with_passphrase(slot, passphrase):
    """Returns the master key, or None if the passphrase is wrong."""
    settings = json.loads(slot.header)
    argon2id = Argon2id(
        salt=bytes.fromhex(settings["salt"]),
        length=32,
        iterations=settings["passes"],
        lanes=settings["threads"],
        memory_cost=settings["memory"],
    )
    passphrase_key = argon2id.derive(unicodedata.normalize("NFC", passphrase).encode())
    return decrypt(passphrase_key, slot.by_passphrase, b"master key by passphrase", slot.header)


def unlock_with_recovery_key(slot, private_key):
    """Returns the master key, or None if the recovery key is wrong."""
    suite = hpke.Suite(hpke.KEM.MLKEM768_X25519, hpke.KDF.HKDF_SHA256, hpke.AEAD.AES_256_GCM)
    info = with_lengths(b"master key by recovery key", slot.header)
    try:
        return suite.decrypt(slot.by_recovery_key, private_key, info)
    except InvalidTag:
        return None


def decode_recovery_key(code):
    """Returns the 16 random bytes that the recovery key stands for."""
    code = "".join(c for c in code if not c.isspace() and unicodedata.category(c) != "Pd")
    code = code.upper().replace("O", "0").replace("I", "1").replace("L", "1")
    values = [RECOVERY_KEY_CHARACTERS.find(character) for character in code]
    number = 0
    for value in values:
        number = number * 32 + value
    random_bits, check = divmod(number, 2**12)

    remainder = random_bits << 12
    for shift in reversed(range(128)):
        if remainder >> (shift + 12) & 1:
            remainder ^= 0x1D31 << shift
    if len(values) != 28 or -1 in values or check != remainder ^ 0xFFF:
        sys.exit("The recovery key was mistyped. Check every character and try again.")
    return random_bits.to_bytes(16, "big")


def recovery_key_pair(random_bytes):
    seeds = hashlib.shake_256(derive_key(random_bytes, b"deerdairy/v1/recovery-key")).digest(96)
    mlkem = MLKEM768PrivateKey.from_seed_bytes(seeds[:64])
    x25519 = X25519PrivateKey.from_private_bytes(seeds[64:])
    public_key = mlkem.public_key().public_bytes_raw() + x25519.public_key().public_bytes_raw()
    return hpke.MLKEM768X25519PrivateKey(mlkem, x25519), public_key


def read_tables(folder):
    """Returns the rows of each table. A table that cannot be read counts as empty."""
    if not Path(folder, "journal.db").is_file():
        sys.exit(f"There is no journal in {folder}. The file journal.db is missing.")
    tables = {}
    with tempfile.TemporaryDirectory() as temporary:
        # SQLite may have to undo an interrupted save, so it works on a copy.
        for name in ("journal.db", "journal.db-journal"):
            if Path(folder, name).exists():
                shutil.copyfile(Path(folder, name), Path(temporary, name))
        with closing(sqlite3.connect(Path(temporary, "journal.db"))) as database:
            # The header must be used exactly as it is stored.
            database.text_factory = bytes
            for table in ("keys_a", "keys_b", "top", "groups", "records"):
                try:
                    tables[table] = database.execute(f"SELECT * FROM {table}").fetchall()
                except (sqlite3.Error, UnicodeError):
                    tables[table] = []
    if not tables["keys_a"] and not tables["keys_b"]:
        sys.exit(f"The file journal.db in {folder} is not a journal, or it is damaged.")
    return tables


def read_key_slot(rows):
    """Returns the columns of a key slot, or None if it is damaged."""
    try:
        [row] = rows
        *columns, checksum = [column or b"" for column in row]
        if hashlib.sha256(with_lengths(*columns)).digest() != checksum:
            return None
        header = json.loads(columns[0])
        if header["formatVersion"] > 1:
            sys.exit(
                f"This journal has the newer format {header['formatVersion']}, which this program "
                f"cannot read. Deer Dairy {header['oldestAppVersion']} or later can open it."
            )
        accepted = (
            len(bytes.fromhex(header["salt"])) == 16
            and 262144 <= header["memory"] <= 1048576
            and 3 <= header["passes"] <= 12
            and 4 <= header["threads"] <= 16
        )
        return KeySlot(*columns, checksum) if accepted else None
    except (KeyError, TypeError, ValueError):
        return None


def leave_out(folder, item, problem):
    """Warns if the journal is complete without this record. Otherwise, stops the program."""
    what = f"the record {item['id']} ({item['description']!r}) {problem}"
    if item["type"] != "replaceable file":
        damaged(folder, what)
    warn(f"In {folder}, {what}. Nothing is lost, because the app can make this file again.")


def read_records(folder, tables, master_key, top):
    """Returns the content of each record, with the item that lists it in its group."""
    record_key = derive_key(master_key, b"deerdairy/v1/records")
    groups, pieces, records = dict(tables["groups"]), dict(tables["records"]), []
    for number in range(256):
        piece = groups.pop(number, None)
        group = decrypt_json(summary_key(master_key), piece, b"group", bytes([number]))
        if group is None or group["version"] != top["groups"][number]:
            damaged(folder, f"its group {number} is missing, damaged or out of date")
        for item in group["items"]:
            identifier = bytes.fromhex(item["id"])
            record = decrypt_json(record_key, pieces.pop(identifier, None), b"record", identifier)
            if record is None or record["version"] != item["version"]:
                leave_out(folder, item, "is missing, damaged or out of date")
            else:
                records.append((item, record["content"]))
    if groups or pieces:
        damaged(folder, "it has groups or records that should not be there")
    return records


def read_journal(folder, unlock, wrong_key_message, recovery_public_key=None):
    """Checks everything except the files. Returns the master key, body, top and records."""
    tables = read_tables(folder)
    slots = {name: read_key_slot(tables[name]) for name in ("keys_a", "keys_b")}
    if not any(slots.values()):
        damaged(folder, "both of its key slots, keys_a and keys_b, are missing or damaged")
    top_piece = tables["top"][0][0] if len(tables["top"]) == 1 else None

    is_unlocked = False
    for slot in filter(None, slots.values()):
        master_key = unlock(slot)
        if master_key is None:
            continue
        is_unlocked = True
        body = decrypt_body(slot, master_key)
        top = decrypt_json(summary_key(master_key), top_piece, b"top")
        if body is None or top is None or top["keySlots"] != slot.checksum.hex():
            continue
        if recovery_public_key and body.get("recoveryPublicKey") != recovery_public_key.hex():
            continue
        for name in slots:
            if slots[name] != slot:
                warn(f"The key slot {name} in {folder} is damaged or old. The other one was used.")
        return master_key, body, top, read_records(folder, tables, master_key, top)
    if is_unlocked:
        damaged(folder, "its key slots or its table 'top' are damaged or do not match")
    sys.exit(wrong_key_message)


def check_file(folder, identifier, content, save_as=os.devnull):
    """Decrypts a file, and can save it. Returns what is wrong with it, or None."""
    path = Path(folder, "attachments", content["file"])
    if not path.is_file():
        return "missing"
    count = max(1, math.ceil(content["size"] / FILE_PART_SIZE))
    if path.stat().st_size != content["size"] + count * ENCRYPTION_SIZE:
        return "damaged"

    key = bytes.fromhex(content["key"])
    checksum = hashlib.sha256()
    with open(path, "rb") as encrypted, open(save_as, "wb") as saved:
        for position in range(count):
            piece = encrypted.read(FILE_PART_SIZE + ENCRYPTION_SIZE)
            numbers = position.to_bytes(8, "big"), count.to_bytes(8, "big")
            part = decrypt(key, piece, b"file piece", bytes.fromhex(identifier), *numbers)
            if part is None:
                return "damaged"
            checksum.update(part)
            saved.write(part)
    return None if checksum.hexdigest() == content["sha256"] else "damaged"


def ask(prompt):
    if sys.stdin.isatty():
        # On Windows, getpass returns an emoji as two halves, which this joins.
        return getpass.getpass(prompt).encode("utf-16", "surrogatepass").decode("utf-16")
    # Some Windows programs put a byte order mark before the text.
    return sys.stdin.buffer.readline().decode("utf-8-sig").rstrip("\r\n")


def main():
    parser = argparse.ArgumentParser(description="Checks a journal and prints it as JSON.")
    parser.add_argument("journal", metavar="JOURNAL", help="the folder that contains journal.db")
    parser.add_argument(
        "--recovery-key",
        action="store_true",
        help="ask for the recovery key instead of the passphrase",
    )
    parser.add_argument(
        "--older-copy",
        metavar="FOLDER",
        help="print this older copy of the journal instead, using a key kept in JOURNAL",
    )
    parser.add_argument(
        "--save-files",
        metavar="FOLDER",
        help="also save the decrypted files in this new folder, named by their id in the output",
    )
    arguments = parser.parse_args()
    if sqlite3.sqlite_version_info < (3, 37):
        sys.exit("This Python has a version of SQLite that is too old. Install a newer Python.")
    if arguments.save_files and os.path.lexists(arguments.save_files):
        sys.exit(f"{arguments.save_files} already exists. Choose a new folder for the files.")

    folder = arguments.journal
    if arguments.recovery_key:
        private_key, public_key = recovery_key_pair(decode_recovery_key(ask("Recovery key: ")))
        unlock = lambda slot: unlock_with_recovery_key(slot, private_key)
        wrong_key_message = "The recovery key is wrong, or this journal has no recovery key."
    else:
        passphrase, public_key = ask("Passphrase: "), None
        unlock = lambda slot: unlock_with_passphrase(slot, passphrase)
        wrong_key_message = "The passphrase is wrong."
    master_key, body, top, records = read_journal(folder, unlock, wrong_key_message, public_key)

    if arguments.older_copy:
        kept_keys = [master_key]
        for item, content in records:
            if item["type"] == "older keys":
                kept_keys += [bytes.fromhex(key) for key in content["masterKeys"]]
        folder = arguments.older_copy
        unlock = lambda slot: next((key for key in kept_keys if decrypt_body(slot, key)), None)
        wrong_key_message = f"{arguments.journal} has no key for the copy in {folder}."
        _, body, top, records = read_journal(folder, unlock, wrong_key_message)

    output = {
        "contentVersion": body["contentVersion"],
        "lastChange": top.get("lastChange"),
        "records": [],
        "files": [],
    }
    files = []
    for item, content in records:
        entry = {"id": item["id"], "description": item["description"]}
        if item["type"] == "record":
            output["records"].append({**entry, "content": content})
        elif item["type"] != "older keys":
            problem = check_file(folder, item["id"], content)
            if problem:
                leave_out(folder, item, f"needs attachments/{content['file']}, which is {problem}")
                continue
            entry.update({field: content[field] for field in ("name", "type", "size", "sha256")})
            entry["replaceable"] = item["type"] == "replaceable file"
            output["files"].append(entry)
            files.append((item["id"], content))

    if arguments.save_files:
        os.mkdir(arguments.save_files)
        for identifier, content in files:
            if check_file(folder, identifier, content, Path(arguments.save_files, identifier)):
                sys.exit(
                    f"The file attachments/{content['file']} changed while this program was running, "
                    "so not all files were saved. Try again with another new folder."
                )

    text = json.dumps(output, ensure_ascii=False, allow_nan=False, indent=2) + "\n"
    # Without closing the output here, a full disk would not be reported.
    with sys.stdout.buffer as standard_output:
        standard_output.write(text.encode())


if __name__ == "__main__":
    try:
        main()
    except (Exception, KeyboardInterrupt) as error:
        sys.exit(f"The program stopped before it finished. {type(error).__name__}: {error}")
