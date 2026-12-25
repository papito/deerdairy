package securestore

import (
	"bytes"
	"context"
	"log/slog"
	"time"
)

// ChangePassphrase replaces the passphrase. Even though the journal is open, it needs the current passphrase or the
// recovery key, and returns ErrWrongSecret if that is wrong. The recovery key stays the same. Older copies of the
// journal still open with the old passphrase.
//
// This encrypts every record again, which can take several seconds. Meanwhile, the disk needs free space for a second
// copy of the database. Damaged records of replaceable files are dropped. If there is any other damage, ChangePassphrase
// returns ErrDamaged.
func (s *Store) ChangePassphrase(ctx context.Context, current Secret, passphrase Passphrase) error {
	return s.changeSecrets(ctx, "changed the passphrase", current, passphrase, func(public publicKey) publicKey { return public })
}

// SetRecoveryKey adds or replaces the recovery key. It needs the current passphrase, and otherwise works like
// ChangePassphrase.
func (s *Store) SetRecoveryKey(ctx context.Context, current Passphrase, recoveryKey RecoveryKey) error {
	return s.changeSecrets(ctx, "set a new recovery key", current, current, func(publicKey) publicKey { return recoveryKey.publicKey() })
}

// RemoveRecoveryKey leaves the passphrase as the only way to open the journal. It needs the current passphrase, and
// otherwise works like ChangePassphrase.
func (s *Store) RemoveRecoveryKey(ctx context.Context, current Passphrase) error {
	return s.changeSecrets(ctx, "removed the recovery key", current, current, func(publicKey) publicKey { return nil })
}

func (s *Store) HasRecoveryKey() bool { return s.current().body.RecoveryPublicKey != nil }

// IsRecoveryKey tells whether this is the recovery key that opens the journal.
func (s *Store) IsRecoveryKey(recoveryKey RecoveryKey) bool {
	return bytes.Equal(s.current().body.RecoveryPublicKey, recoveryKey.publicKey())
}

// changeSecrets calls newPublic with the public key of the current recovery key, to get that of the next one.
func (s *Store) changeSecrets(ctx context.Context, event string, current Secret, passphrase Passphrase, newPublic func(publicKey) publicKey) error {
	start := time.Now()
	// Turning passphrases into keys is slow, so this lock stops only other changes of secrets.
	s.changing.Lock()
	defer s.changing.Unlock()
	slot, err := s.slotOfIntactJournal()
	if err != nil {
		return err
	}
	if _, err := current.unlocker()(slot); err != nil {
		return err
	}
	if err := s.stopped(ctx); err != nil {
		return err
	}
	settings := newArgon2Settings()
	passphraseKey, err := passphrase.key(settings)
	if err != nil {
		return err
	}
	if err := s.save(ctx, time.Time{}, false, func(tx *Tx) error {
		return tx.changeMasterKey(settings, passphraseKey, newPublic(publicKey(tx.body.RecoveryPublicKey)))
	}); err != nil {
		return err
	}
	slog.Info(event, "took", time.Since(start))
	return nil
}

func (s *Store) slotOfIntactJournal() (keySlot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.checkIntact()
	return s.slot, err
}

// changeMasterKey encrypts everything with a new master key. Records keep their versions, because their content stays
// the same.
func (tx *Tx) changeMasterKey(settings argon2Settings, passphraseKey key, public publicKey) error {
	record, older, err := tx.reader().olderKeys(tx.ctx)
	if err != nil {
		return tx.fail(err)
	}
	// These are only records of replaceable files, because other damage stops every save. They cannot be decrypted, but
	// their files can be made again.
	for id := range tx.summary.damaged {
		if err := tx.Delete(id); err != nil {
			return err
		}
	}
	master := newKey()
	slot, err := newKeySlot(tx.slot.parsed.Journal, master, settings, passphraseKey, public, tx.body.ContentVersion)
	if err != nil {
		return tx.fail(err)
	}
	next, err := slot.unlockedBy(master)
	if err != nil {
		return tx.fail(err)
	}
	// When SQLite moves rows to other pages, it can leave copies of them in the unused space of the old pages. It clears
	// that space only when a whole table is emptied or dropped.
	if _, err := tx.db.ExecContext(tx.ctx, `DELETE FROM groups; ALTER TABLE records RENAME TO old_records; `+recordsTable); err != nil {
		return tx.fail(err)
	}
	atStep()
	for number := range tx.summary.groups {
		if err := tx.encryptGroup(byte(number), next.recordKey); err != nil {
			return tx.fail(err)
		}
	}
	if _, err := tx.db.ExecContext(tx.ctx, `DROP TABLE old_records`); err != nil {
		return tx.fail(err)
	}
	atStep()
	if err := slot.write(tx.ctx, tx.db); err != nil {
		return tx.fail(err)
	}
	atStep()
	older = append(older, tx.master)
	next.summary = tx.summary
	next.summary.KeySlots = slot.checksum()
	tx.opened = next
	return tx.putOlderKeys(record, older)
}

// encryptGroup moves the records of a group to the new table and encrypts them with another key.
func (tx *Tx) encryptGroup(number byte, k key) error {
	for _, i := range *tx.summary.change(number) {
		sealed, err := readData(tx.ctx, tx.db, `DELETE FROM old_records WHERE id = ? RETURNING data`, i.ID[:])
		if err != nil {
			return err
		}
		plaintext, err := tx.recordKey.open(recordPlace(i.ID), sealed)
		if err != nil {
			return ErrDamaged
		}
		if sealed, err = k.sealChecked(recordPlace(i.ID), plaintext); err != nil {
			return err
		}
		if _, err := tx.db.ExecContext(tx.ctx, `INSERT INTO records (id, data) VALUES (?, ?)`, i.ID[:], sealed); err != nil {
			return err
		}
		atStep()
	}
	return nil
}
