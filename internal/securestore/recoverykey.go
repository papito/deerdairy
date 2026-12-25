package securestore

import (
	"bytes"
	"crypto/hpke"
	"crypto/rand"
	"encoding/base32"
	"encoding/binary"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// RecoveryKeyTypoError says what is wrong with a mistyped recovery key. It reports only one problem. If every field is
// empty, at least one character is wrong.
type RecoveryKeyTypoError struct {
	Unusable   string // the characters that no recovery key has, as they were typed
	Group      int    // the first group that is too short or too long, counted from 1
	Characters int    // how many there are in that group, or in the whole key if Group is 0
}

func (*RecoveryKeyTypoError) Error() string { return "the recovery key was mistyped" }

// RecoveryKey is the code that unlocks a journal when the passphrase is forgotten. It prints as
// "[hidden]", and only Reveal shows it.
type RecoveryKey struct{ hidden[[16]byte] }

func NewRecoveryKey() RecoveryKey {
	var data [16]byte
	rand.Read(data[:])
	return RecoveryKey{hide(data)}
}

const recoveryKeyLength = 28

const recoveryCharacters = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// Crockford's Base32.
var recoveryAlphabet = base32.NewEncoding(recoveryCharacters).WithPadding(base32.NoPadding)

// Reveal returns the code as the writer should keep it, in seven groups of four characters.
func (k RecoveryKey) Reveal() string {
	data := k.value()
	// Base32 needs whole bytes, but the code holds 140 bits. Four zero bits fill the last byte, and
	// the character they add is cut off.
	padded := binary.BigEndian.AppendUint16(data[:], crc12(data[:])<<4)
	code := []byte(recoveryAlphabet.EncodeToString(padded))[:recoveryKeyLength]
	return string(bytes.Join(slices.Collect(slices.Chunk(code, 4)), []byte("-")))
}

// ParseRecoveryKey ignores case, spaces and dashes, and accepts O for 0, and I and L for 1. If the text cannot be a recovery
// key, it returns a RecoveryKeyTypoError.
func ParseRecoveryKey(text string) (RecoveryKey, error) {
	groups := strings.FieldsFunc(text, func(r rune) bool { return unicode.IsSpace(r) || unicode.Is(unicode.Dash, r) })
	unusable := ""
	code := strings.Map(func(typed rune) rune {
		r := unicode.ToUpper(typed)
		switch r {
		case 'O':
			return '0'
		case 'I', 'L':
			return '1'
		}
		if !strings.ContainsRune(recoveryCharacters, r) && !strings.ContainsRune(unusable, typed) {
			unusable += string(typed)
		}
		return r
	}, strings.Join(groups, ""))
	if unusable != "" {
		return RecoveryKey{}, &RecoveryKeyTypoError{Unusable: unusable}
	}
	if len(groups) == recoveryKeyLength/4 {
		for i, group := range groups {
			if count := utf8.RuneCountInString(group); count != 4 {
				return RecoveryKey{}, &RecoveryKeyTypoError{Group: i + 1, Characters: count}
			}
		}
	}
	if len(code) != recoveryKeyLength {
		return RecoveryKey{}, &RecoveryKeyTypoError{Characters: len(code)}
	}
	padded, err := recoveryAlphabet.DecodeString(code + "0")
	if err != nil || binary.BigEndian.Uint16(padded[16:]) != crc12(padded[:16])<<4 {
		return RecoveryKey{}, &RecoveryKeyTypoError{}
	}
	return RecoveryKey{hide([16]byte(padded))}, nil
}

// crc12 is CRC-12/GSM.
func crc12(data []byte) uint16 {
	var register uint16
	for _, b := range data {
		register ^= uint16(b) << 4
		for range 8 {
			register <<= 1
			if register&0x1000 != 0 {
				register ^= 0x1d31
			}
		}
	}
	return register ^ 0xfff
}

type publicKey []byte

func (k RecoveryKey) publicKey() publicKey {
	return k.privateKey().PublicKey().Bytes()
}

func (k RecoveryKey) privateKey() hpke.PrivateKey {
	data := k.value()
	seed := derive(data[:], forRecoveryKey).value()
	private, err := hpke.MLKEM768X25519().NewPrivateKey(seed[:])
	if err != nil {
		panic(err)
	}
	return private
}
