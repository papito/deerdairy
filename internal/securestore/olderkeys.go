package securestore

import (
	"context"
	"encoding/json/v2"
	"errors"
	"slices"
)

// olderKeys is the content of the record that keeps the keys of older copies.
type olderKeys struct {
	MasterKeys []hexBytes `json:"masterKeys"` // starting with the oldest
}

// KeyID identifies the key that the journal is encrypted with, and gives nothing away about it. It changes when the
// passphrase or recovery key changes, but copies from before that keep the old one.
func (s *Store) KeyID() ID { return s.current().keyID }

// OlderKeyIDs lists the keys of older copies that the journal has, starting with the oldest.
func (s *Store) OlderKeyIDs() ([]ID, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.settle(s.db); err != nil {
		return nil, err
	}
	_, keys, err := s.reader().olderKeys(context.Background())
	var ids []ID
	for _, k := range keys {
		ids = append(ids, k.id())
	}
	return ids, s.explain(err)
}

// ForgetKey removes a key of older copies. Copies that need this key then open only with their own passphrase or
// recovery key. It returns ErrNotFound if the key is not in OlderKeyIDs.
func (tx *Tx) ForgetKey(id ID) error {
	if tx.err != nil {
		return tx.err
	}
	record, keys, err := tx.reader().olderKeys(tx.ctx)
	if err != nil {
		return tx.fail(err)
	}
	index := slices.IndexFunc(keys, func(k key) bool { return k.id() == id })
	if index < 0 {
		return ErrNotFound
	}
	return tx.putOlderKeys(record, slices.Delete(keys, index, index+1))
}

func (s *Store) unlocker() func(keySlot) (key, error) {
	keys, err := s.allKeys()
	return func(slot keySlot) (key, error) {
		if err != nil {
			return key{}, err
		}
		for _, master := range keys {
			if _, err := slot.unlockedBy(master); err == nil {
				return master, nil
			}
		}
		return key{}, ErrWrongSecret
	}
}

func (s *Store) allKeys() ([]key, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.settle(s.db); err != nil {
		return nil, err
	}
	_, keys, err := s.reader().olderKeys(context.Background())
	if errors.Is(err, ErrDamaged) {
		err = nil // the current key can still open the copies made with it
	}
	return append(keys, s.master), s.explain(err)
}

// olderKeys also returns the identifier of the record with the keys. It is ID{} if there is no such record.
func (r reader) olderKeys(ctx context.Context) (record ID, keys []key, err error) {
	for _, group := range r.summary.groups {
		index := slices.IndexFunc(group.Items, func(i item) bool { return i.Type == typeOlderKeys })
		if index < 0 {
			continue
		}
		found, err := r.find(ctx, group.Items[index].ID, typeOlderKeys)
		if err != nil {
			return ID{}, nil, err
		}
		var stored olderKeys
		if err := json.Unmarshal(found.Content, &stored); err != nil {
			return ID{}, nil, ErrDamaged
		}
		for _, data := range stored.MasterKeys {
			if len(data) != 32 {
				return ID{}, nil, ErrDamaged
			}
			keys = append(keys, key{hide([32]byte(data))})
		}
		return found.id, keys, nil
	}
	return ID{}, nil, nil
}

func (tx *Tx) putOlderKeys(record ID, keys []key) error {
	if len(keys) == 0 {
		return tx.Delete(record)
	}
	if record == (ID{}) {
		record = NewID()
	}
	var stored olderKeys
	for _, k := range keys {
		data := k.value()
		stored.MasterKeys = append(stored.MasterKeys, data[:])
	}
	content, err := json.Marshal(stored)
	if err != nil {
		return tx.fail(errNotJSON)
	}
	return tx.put(record, typeOlderKeys, "", content)
}
