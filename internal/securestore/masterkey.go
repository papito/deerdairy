package securestore

import (
	"crypto/hpke"
	"errors"
)

var ErrWrongSecret = errors.New("wrong passphrase or recovery key")

// lock encrypts the master key with a key made from the passphrase.
func (k key) lock(master key, header []byte) []byte {
	data := master.value()
	return k.seal(passphrasePlace(header), data[:])
}

func (k key) unlock(locked, header []byte) (key, error) {
	return unlocked(k.open(passphrasePlace(header), locked))
}

func (k publicKey) lock(master key, header []byte) ([]byte, error) {
	public, err := hpke.MLKEM768X25519().NewPublicKey(k)
	if err != nil {
		return nil, err
	}
	data := master.value()
	return hpke.Seal(public, hpke.HKDFSHA256(), hpke.AES256GCM(), recoveryPlace(header).context(), data[:])
}

func (k RecoveryKey) unlock(locked, header []byte) (key, error) {
	return unlocked(hpke.Open(k.privateKey(), hpke.HKDFSHA256(), hpke.AES256GCM(), recoveryPlace(header).context(), locked))
}

func unlocked(master []byte, err error) (key, error) {
	if err != nil || len(master) != 32 {
		return key{}, ErrWrongSecret
	}
	return key{hide([32]byte(master))}, nil
}
