package securestore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"regexp"
	"slices"
)

const (
	formatVersion          = 1
	oldestAppForThisFormat = "1.0.0"
)

var ErrKeySlotsDamaged = errors.New("both key slots are damaged")

// NewerVersionError means that a newer version of the app wrote the journal.
type NewerVersionError struct {
	OldestApp string // the oldest app version that can open it
}

func (e *NewerVersionError) Error() string {
	return "the journal needs app version " + e.OldestApp + " or later"
}

// ContentVersion says how the content of the records is structured.
type ContentVersion struct {
	Number    int    `json:"contentVersion"`
	OldestApp string `json:"oldestAppVersion"` // the oldest app version that can open it
}

type header struct {
	Journal ID `json:"journal"`
	version
	Salt    hexBytes `json:"salt"`
	Memory  int      `json:"memory"`
	Passes  int      `json:"passes"`
	Threads int      `json:"threads"`
}

// Every format has these two fields, with these names.
type version struct {
	FormatVersion int    `json:"formatVersion"`
	OldestApp     string `json:"oldestAppVersion"`
}

func (h header) argon2Settings() argon2Settings {
	return argon2Settings{[16]byte(h.Salt), h.Memory, h.Passes, h.Threads}
}

// Anyone could have changed the header, and the app shows this version to the writer.
var appVersion = regexp.MustCompile(`^[0-9]{1,5}(\.[0-9]{1,5}){1,2}$`)

func (h header) valid() bool {
	return h.FormatVersion == formatVersion && len(h.Salt) == len(argon2Settings{}.salt) && h.argon2Settings().check() == nil
}

type keySlotBody struct {
	ContentVersion
	RecoveryPublicKey hexBytes `json:"recoveryPublicKey,omitzero"`
}

type keySlot struct {
	problem Problem // if there is one, the other fields are empty

	header        []byte // its exact bytes are authenticated by the other fields
	byPassphrase  []byte
	byRecoveryKey []byte // empty without a recovery key
	body          []byte

	parsed header
}

// Secret is a Passphrase or a RecoveryKey.
type Secret interface {
	CopySecret
	secret()
}

// CopySecret opens a copy of a journal. It is a Secret, or what Store.CopyTo returned.
type CopySecret interface {
	// unlocker returns a function that unlocks the master key. It returns ErrWrongSecret if the secret
	// does not fit.
	unlocker() func(keySlot) (key, error)
}

func (Passphrase) secret()  {}
func (RecoveryKey) secret() {}

func (p Passphrase) unlocker() func(keySlot) (key, error) {
	derived := make(map[argon2Settings]key)
	return func(slot keySlot) (key, error) {
		settings := slot.parsed.argon2Settings()
		k, found := derived[settings]
		if !found {
			var err error
			if k, err = p.key(settings); err != nil {
				return key{}, err
			}
			derived[settings] = k
		}
		return k.unlock(slot.byPassphrase, slot.header)
	}
}

func (k RecoveryKey) unlocker() func(keySlot) (key, error) {
	return func(slot keySlot) (key, error) {
		master, err := k.unlock(slot.byRecoveryKey, slot.header)
		if err != nil {
			return key{}, err
		}
		// The recovery key keeps working after a passphrase change only if the stored public key is its own.
		if body, err := slot.open(master.derive(forSummary)); err != nil || !bytes.Equal(body.RecoveryPublicKey, k.publicKey()) {
			return key{}, ErrDamaged
		}
		return master, nil
	}
}

// unlocker is for a master key that is already known.
func (k key) unlocker() func(keySlot) (key, error) {
	return func(slot keySlot) (key, error) {
		if _, err := slot.unlockedBy(k); err != nil {
			return key{}, ErrWrongSecret
		}
		return k, nil
	}
}

// newKeySlot locks the master key with passphraseKey, which must be made with these settings, and with the
// public key unless it is nil.
func newKeySlot(journal ID, master key, settings argon2Settings, passphraseKey key, public publicKey, content ContentVersion) (keySlot, error) {
	parsed := header{journal, version{formatVersion, oldestAppForThisFormat}, settings.salt[:], settings.memory, settings.passes, settings.threads}
	text, err := json.Marshal(parsed)
	if err != nil {
		return keySlot{}, err
	}

	slot := keySlot{header: text, byPassphrase: passphraseKey.lock(master, text), parsed: parsed}
	if unlocked, err := passphraseKey.unlock(slot.byPassphrase, text); err != nil || unlocked.value() != master.value() {
		return keySlot{}, errNotSealed
	}
	if public != nil {
		if slot.byRecoveryKey, err = public.lock(master, text); err != nil {
			return keySlot{}, err
		}
	}
	slot.body, err = master.derive(forSummary).sealJSON(slot.bodyPlace(), keySlotBody{content, hexBytes(public)})
	return slot, err
}

func (s keySlot) bodyPlace() place {
	return place{"key slot", [][]byte{s.header, s.byPassphrase, s.byRecoveryKey}}
}

func (s keySlot) open(summaryKey key) (body keySlotBody, err error) {
	err = summaryKey.openJSON(s.bodyPlace(), s.body, &body)
	return body, err
}

// unlockedBy returns what the master key gives access to, without the summary.
func (s keySlot) unlockedBy(master key) (opened, error) {
	found := opened{slot: s, master: master, recordKey: master.derive(forRecords), summaryKey: master.derive(forSummary)}
	var err error
	found.body, err = s.open(found.summaryKey)
	return found, err
}

func (s keySlot) checksum() []byte {
	return checksumOf([][]byte{s.header, s.byPassphrase, s.byRecoveryKey, s.body})
}

func checksumOf(fields [][]byte) []byte {
	sum := sha256.Sum256(joinFields(fields))
	return sum[:]
}

func (s keySlot) write(ctx context.Context, tx *sql.Tx) error {
	for _, table := range []string{"keys_a", "keys_b"} {
		_, err := tx.ExecContext(ctx, `DELETE FROM `+table+`; INSERT INTO `+table+` VALUES (?, ?, ?, ?, ?)`,
			string(s.header), s.byPassphrase, s.byRecoveryKey, s.body, s.checksum())
		if err != nil {
			return err
		}
	}
	return nil
}

// keySlots are the rows of keys_a and keys_b.
type keySlots [2]keySlot

func (s keySlots) first() keySlot {
	if s[0].problem == "" {
		return s[0]
	}
	return s[1]
}

func (s keySlots) same() bool {
	return bytes.Equal(s[0].checksum(), s[1].checksum())
}

// unlock tries both key slots if they differ. One could be from an older copy of the journal, and open with an old
// passphrase. If neither opens, the error says why.
func (s keySlots) unlock(unlock func(keySlot) (key, error)) (unlocked []opened, failure error) {
	failure = ErrKeySlotsDamaged
	for i, slot := range s {
		if slot.problem != "" || i == 1 && s.same() {
			continue
		}
		master, err := unlock(slot)
		if errors.Is(err, ErrWrongSecret) {
			failure = err
			continue
		} else if errors.Is(err, ErrDamaged) {
			continue
		} else if err != nil {
			return nil, err
		}
		if found, err := slot.unlockedBy(master); err == nil {
			unlocked = append(unlocked, found)
		}
	}
	return unlocked, failure
}

// readKeySlots returns at least one key slot without a problem. It refuses a journal with a newer format,
// whose tables can be different.
func readKeySlots(ctx context.Context, db querier, path string) (slots keySlots, err error) {
	tables, err := tablesOf(ctx, db)
	if err != nil {
		return slots, err
	}
	if empty, err := isEmpty(path); err != nil {
		return slots, err
	} else if empty {
		return slots, ErrNotFound
	}
	for i, table := range []string{"keys_a", "keys_b"} {
		if slots[i], err = readKeySlot(ctx, db, table); isUnreadable(err) {
			slots[i] = keySlot{problem: Changed}
		} else if err != nil {
			return slots, err
		}
	}
	if !slices.Equal(tables, schema) {
		return slots, ErrUnreadable
	}
	if slots.first().problem != "" {
		return slots, ErrKeySlotsDamaged
	}
	return slots, nil
}

// readKeySlot relies on what is the same in every format: the first column is the header, and the last one is
// the checksum of all the others.
func readKeySlot(ctx context.Context, db querier, table string) (slot keySlot, err error) {
	rows, err := db.QueryContext(ctx, `SELECT * FROM `+table)
	if err != nil {
		return slot, err
	}
	defer func() { _ = rows.Close() }()
	columns, err := rows.Columns()
	if err != nil {
		return slot, err
	}
	values, targets := make([][]byte, len(columns)), make([]any, len(columns))
	for i := range values {
		targets[i] = &values[i]
	}
	count := 0
	for ; rows.Next(); count++ {
		if err := rows.Scan(targets...); err != nil {
			return slot, err
		}
	}
	if err := rows.Err(); err != nil {
		return slot, err
	}

	if count == 0 {
		return keySlot{problem: Missing}, nil
	}
	last := len(values) - 1
	if count != 1 || !bytes.Equal(checksumOf(values[:last]), values[last]) {
		return keySlot{problem: Changed}, nil
	}
	var written version
	if err := json.Unmarshal(values[0], &written); err != nil || !appVersion.MatchString(written.OldestApp) {
		return keySlot{problem: Changed}, nil
	}
	if written.FormatVersion > formatVersion {
		return slot, &NewerVersionError{written.OldestApp}
	}
	var parsed header
	if err := json.Unmarshal(values[0], &parsed); err != nil || len(values) != 5 || !parsed.valid() {
		return keySlot{problem: Changed}, nil
	}
	return keySlot{"", values[0], values[1], values[2], values[3], parsed}, nil
}
