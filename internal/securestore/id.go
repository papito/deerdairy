package securestore

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
)

type ID [16]byte

func NewID() ID {
	var id ID
	rand.Read(id[:])
	return id
}

func (id ID) String() string {
	return hex.EncodeToString(id[:])
}

func (id ID) compare(other ID) int { return bytes.Compare(id[:], other[:]) }

// ParseID accepts only the form String prints, so equal identifiers always have equal text.
func ParseID(text string) (ID, error) {
	data, err := hex.DecodeString(text)
	if err != nil || len(data) != len(ID{}) || hex.EncodeToString(data) != text {
		return ID{}, errors.New("invalid identifier")
	}
	return ID(data), nil
}

func (id ID) MarshalText() ([]byte, error) {
	return hex.AppendEncode(nil, id[:]), nil
}

func (id *ID) UnmarshalText(text []byte) (err error) {
	*id, err = ParseID(string(text))
	return err
}

// hexBytes is written to JSON in hex.
type hexBytes []byte

func (b hexBytes) MarshalText() ([]byte, error) {
	return hex.AppendEncode(nil, b), nil
}

func (b *hexBytes) UnmarshalText(text []byte) (err error) {
	*b, err = hex.AppendDecode(nil, text)
	return err
}
