package securestore

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
)

type key struct{ hidden[[32]byte] }

func newKey() key {
	var data [32]byte
	rand.Read(data[:])
	return key{hide(data)}
}

type purpose string

const (
	forRecords     purpose = "deerdairy/v1/records"
	forSummary     purpose = "deerdairy/v1/summary"
	forRecoveryKey purpose = "deerdairy/v1/recovery-key"
)

func derive(secret []byte, p purpose) key {
	data, err := hkdf.Key(sha256.New, secret, nil, string(p), 32)
	if err != nil {
		panic(err)
	}
	return key{hide([32]byte(data))}
}

// A place says what a sealed piece is and where it belongs. The piece opens nowhere else.
type place struct {
	kind   string
	fields [][]byte
}

func recordPlace(id ID) place             { return place{"record", [][]byte{id[:]}} }
func groupPlace(number byte) place        { return place{"group", [][]byte{{number}}} }
func topPlace() place                     { return place{"top", nil} }
func passphrasePlace(header []byte) place { return place{"master key by passphrase", [][]byte{header}} }
func recoveryPlace(header []byte) place   { return place{"master key by recovery key", [][]byte{header}} }

// context puts a length before each field, so no two places give the same bytes.
func (p place) context() []byte {
	if p.kind == "" {
		panic("a place needs a kind")
	}
	var data []byte
	for _, field := range append([][]byte{[]byte(p.kind)}, p.fields...) {
		data = binary.BigEndian.AppendUint64(data, uint64(len(field)))
		data = append(data, field...)
	}
	return data
}

func (k key) seal(p place, plaintext []byte) []byte {
	return k.aead().Seal(nil, nil, plaintext, p.context())
}

func (k key) open(p place, sealed []byte) ([]byte, error) {
	return k.aead().Open(nil, nil, sealed, p.context())
}

func (k key) aead() cipher.AEAD {
	data := k.value()
	block, err := aes.NewCipher(data[:])
	if err != nil {
		panic(err)
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		panic(err)
	}
	return aead
}
