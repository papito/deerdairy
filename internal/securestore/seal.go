package securestore

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json/v2"
	"errors"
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
	forKeyID       purpose = "deerdairy/v1/key-identifier"
)

func derive(secret []byte, p purpose) key {
	data, err := hkdf.Key(sha256.New, secret, nil, string(p), 32)
	if err != nil {
		panic(err)
	}
	return key{hide([32]byte(data))}
}

func (k key) derive(p purpose) key {
	data := k.value()
	return derive(data[:], p)
}

// id tells keys apart without giving anything away about them.
func (k key) id() ID {
	data := k.derive(forKeyID).value()
	return ID(data[:16])
}

// A place says what a sealed piece is and where it belongs. The piece opens nowhere else.
type place struct {
	kind   string
	fields [][]byte
}

func recordPlace(id ID) place      { return place{"record", [][]byte{id[:]}} }
func groupPlace(number byte) place { return place{"group", [][]byte{{number}}} }
func topPlace() place              { return place{"top", nil} }
func piecePlace(file ID, position, count int64) place {
	return place{"file piece", [][]byte{file[:], binary.BigEndian.AppendUint64(nil, uint64(position)), binary.BigEndian.AppendUint64(nil, uint64(count))}}
}
func passphrasePlace(header []byte) place { return place{"master key by passphrase", [][]byte{header}} }
func recoveryPlace(header []byte) place   { return place{"master key by recovery key", [][]byte{header}} }

func (p place) context() []byte {
	if p.kind == "" {
		panic("a place needs a kind")
	}
	return joinFields(append([][]byte{[]byte(p.kind)}, p.fields...))
}

// joinFields puts a length before each field, so no two lists of fields give the same bytes.
func joinFields(fields [][]byte) []byte {
	var data []byte
	for _, field := range fields {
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

var (
	errNotJSON   = errors.New("the data cannot be written as JSON")
	errNotSealed = errors.New("the encrypted data does not decrypt to the original data")
)

func (k key) sealJSON(p place, value any) ([]byte, error) {
	plaintext, err := json.Marshal(value)
	if err != nil {
		return nil, errNotJSON // err can quote the content
	}
	return k.sealChecked(p, plaintext)
}

// sealChecked also decrypts the result and compares it, so that a mistake is noticed before anything is written.
func (k key) sealChecked(p place, plaintext []byte) ([]byte, error) {
	sealed := k.seal(p, plaintext)
	if opened, err := k.open(p, sealed); err != nil || !bytes.Equal(opened, plaintext) {
		return nil, errNotSealed
	}
	return sealed, nil
}

func (k key) openJSON(p place, sealed []byte, value any) error {
	plaintext, err := k.open(p, sealed)
	if err != nil {
		return err
	}
	return json.Unmarshal(plaintext, value)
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
