package securestore

import (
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

// ParseID accepts only the form String prints, so equal identifiers always have equal text.
func ParseID(text string) (ID, error) {
	data, err := hex.DecodeString(text)
	if err != nil || len(data) != len(ID{}) || hex.EncodeToString(data) != text {
		return ID{}, errors.New("invalid identifier")
	}
	return ID(data), nil
}
