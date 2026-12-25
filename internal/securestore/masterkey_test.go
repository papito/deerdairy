package securestore

import (
	"bytes"
	"errors"
	"slices"
	"testing"
)

func TestMasterKeyUnlocksOnlyWithTheRightSecret(t *testing.T) {
	master, header := newKey(), []byte("header")
	passphraseKey, recoveryKey := newKey(), NewRecoveryKey()

	byPassphrase := passphraseKey.lock(master, header)
	byRecoveryKey, err := recoveryKey.publicKey().lock(master, header)
	if err != nil {
		t.Fatal(err)
	}

	for name, slot := range map[string]struct {
		locked       []byte
		right, wrong func(locked, header []byte) (key, error)
	}{
		"passphrase":   {byPassphrase, passphraseKey.unlock, newKey().unlock},
		"recovery key": {byRecoveryKey, recoveryKey.unlock, NewRecoveryKey().unlock},
	} {
		t.Run(name, func(t *testing.T) {
			unlocked, err := slot.right(slot.locked, header)
			if err != nil {
				t.Fatal(err)
			}
			if unlocked.value() != master.value() {
				t.Error("unlocked a different key")
			}

			for name, try := range map[string]struct {
				unlock         func(locked, header []byte) (key, error)
				locked, header []byte
			}{
				"another secret":     {slot.wrong, slot.locked, header},
				"changed header":     {slot.right, slot.locked, []byte("Header")},
				"no data":            {slot.right, nil, header},
				"first byte missing": {slot.right, slot.locked[1:], header},
			} {
				if _, err := try.unlock(try.locked, try.header); !errors.Is(err, ErrWrongSecret) {
					t.Errorf("%s: %v", name, err)
				}
			}
			for i := range slot.locked {
				changed := bytes.Clone(slot.locked)
				changed[i] ^= 1
				if _, err := slot.right(changed, header); !errors.Is(err, ErrWrongSecret) {
					t.Errorf("byte %d changed: %v", i, err)
				}
			}
		})
	}
}

func TestLockedDataThatIsNotAKeyIsRefused(t *testing.T) {
	k, header := newKey(), []byte("header")
	if _, err := k.unlock(k.seal(passphrasePlace(header), []byte("too short")), header); !errors.Is(err, ErrWrongSecret) {
		t.Error(err)
	}
}

func TestMasterKeyFromTheFormatDocumentUnlocks(t *testing.T) {
	want, header := exampleKey(t, "master key").value(), []byte(example(t, "header"))
	recoveryKey, err := ParseRecoveryKey(example(t, "recovery key"))
	if err != nil {
		t.Fatal(err)
	}
	for name, unlock := range map[string]func(locked, header []byte) (key, error){
		"locked with the passphrase key": exampleKey(t, "passphrase key").unlock,
		"locked with the public key":     recoveryKey.unlock,
	} {
		if master, err := unlock(exampleBytes(t, name), header); err != nil {
			t.Errorf("%s: %v", name, err)
		} else if master.value() != want {
			t.Errorf("%s: got %x", name, master.value())
		}
	}
}

func TestPublicKeyDoesNotUnlockTheMasterKey(t *testing.T) {
	recoveryKey, header := NewRecoveryKey(), []byte("header")
	public := recoveryKey.publicKey()
	locked, err := public.lock(newKey(), header)
	if err != nil {
		t.Fatal(err)
	}

	secret := recoveryKey.value()
	private, err := recoveryKey.privateKey().Bytes()
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{
		"random bits": secret[:],
		"private key": private,
		"code":        []byte(recoveryKey.Reveal()),
	} {
		if bytes.Contains(public, data) {
			t.Errorf("the public key contains the %s", name)
		}
	}
	for i := range len(public) - len(secret) + 1 {
		guess := RecoveryKey{hide([16]byte(public[i:]))}
		if _, err := guess.unlock(locked, header); !errors.Is(err, ErrWrongSecret) {
			t.Fatalf("unlocked with the public key's bytes from %d: %v", i, err)
		}
	}
}

func TestLockingWithADamagedPublicKeyFails(t *testing.T) {
	public := NewRecoveryKey().publicKey()
	for name, damaged := range map[string]publicKey{
		"missing":   nil,
		"too short": public[:len(public)-1],
		"too long":  append(slices.Clone(public), 0),
		"all 0xff":  bytes.Repeat([]byte{0xff}, len(public)),
	} {
		if _, err := damaged.lock(newKey(), []byte("header")); err == nil {
			t.Errorf("%s: locked", name)
		}
	}
}
