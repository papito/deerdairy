package securestore

import (
	"crypto/rand"
	"errors"
	"sync"

	"golang.org/x/crypto/argon2"
	"golang.org/x/text/unicode/norm"
)

// Passphrase is the secret the writer chose. It prints as "[hidden]".
type Passphrase struct{ hidden[string] }

func NewPassphrase(text string) (Passphrase, error) {
	if text == "" {
		return Passphrase{}, errors.New("the passphrase is empty")
	}
	return Passphrase{hide(norm.NFC.String(text))}, nil
}

const (
	minMemory  = 256 * 1024 // KiB
	minPasses  = 3
	minThreads = 4

	// The settings come from a file that anyone could have changed, so they need upper limits. These
	// allow 1 GiB, which a computer with 8 GB can spare, and at most 16 times the minimum work.
	maxMemory  = 4 * minMemory
	maxPasses  = 4 * minPasses
	maxThreads = 4 * minThreads
)

type argon2Settings struct {
	salt                    [16]byte
	memory, passes, threads int
}

func newArgon2Settings() argon2Settings {
	settings := argon2Settings{memory: minMemory, passes: minPasses, threads: minThreads}
	rand.Read(settings.salt[:])
	return settings
}

func (s argon2Settings) check() error {
	if s.memory < minMemory || s.memory > maxMemory ||
		s.passes < minPasses || s.passes > maxPasses ||
		s.threads < minThreads || s.threads > maxThreads {
		return errors.New("the Argon2id settings are outside the accepted range")
	}
	return nil
}

// deriving lets one derivation run at a time, because each uses at least 256 MiB of memory.
var deriving sync.Mutex

func (p Passphrase) key(s argon2Settings) (key, error) {
	if err := s.check(); err != nil {
		return key{}, err
	}
	deriving.Lock()
	defer deriving.Unlock()
	data := argon2.IDKey([]byte(p.value()), s.salt[:], uint32(s.passes), uint32(s.memory), uint8(s.threads), 32)
	return key{hide([32]byte(data))}, nil
}
