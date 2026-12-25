package securestore

import (
	"math"
	"runtime"
	"testing"

	"golang.org/x/text/unicode/norm"
)

func TestPassphraseKeyIsTheSameForEveryUnicodeForm(t *testing.T) {
	text := example(t, "passphrase")
	composed, decomposed := norm.NFC.String(text), norm.NFD.String(text)
	if composed == decomposed {
		t.Fatal("the example has only one form")
	}
	settings := newArgon2Settings()
	settings.salt = [16]byte(exampleBytes(t, "salt"))

	for name, typed := range map[string]string{"composed": composed, "decomposed": decomposed} {
		passphrase, err := NewPassphrase(typed)
		if err != nil {
			t.Fatal(err)
		}
		derived, err := passphrase.key(settings)
		if err != nil {
			t.Fatal(err)
		}
		if derived.value() != exampleKey(t, "passphrase key").value() {
			t.Errorf("%s: got %x", name, derived.value())
		}
	}
}

func TestEmptyPassphraseIsRefused(t *testing.T) {
	if _, err := NewPassphrase(""); err == nil {
		t.Error("accepted")
	}
}

func TestEachJournalGetsItsOwnSalt(t *testing.T) {
	first, second := newArgon2Settings(), newArgon2Settings()
	if first.salt == second.salt {
		t.Error("the same salt twice")
	}
}

func TestArgon2SettingsOutsideTheLimitsAreRefusedWithoutAllocating(t *testing.T) {
	passphrase, err := NewPassphrase("A quiet day at the farm")
	if err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*argon2Settings){
		"too little memory":              func(s *argon2Settings) { s.memory = 256*1024 - 1 },
		"too much memory":                func(s *argon2Settings) { s.memory = 1024*1024 + 1 },
		"no memory":                      func(s *argon2Settings) { s.memory = 0 },
		"negative memory":                func(s *argon2Settings) { s.memory = -256 * 1024 },
		"memory that overflows 32 bits":  func(s *argon2Settings) { s.memory = 1<<32 + 256*1024 },
		"the largest possible number":    func(s *argon2Settings) { s.memory = math.MaxInt },
		"too few passes":                 func(s *argon2Settings) { s.passes = 2 },
		"too many passes":                func(s *argon2Settings) { s.passes = 13 },
		"no passes":                      func(s *argon2Settings) { s.passes = 0 },
		"passes that overflow 32 bits":   func(s *argon2Settings) { s.passes = 1<<32 + 3 },
		"too few threads":                func(s *argon2Settings) { s.threads = 3 },
		"too many threads":               func(s *argon2Settings) { s.threads = 17 },
		"no threads":                     func(s *argon2Settings) { s.threads = 0 },
		"threads that overflow one byte": func(s *argon2Settings) { s.threads = 256 + 4 },
		"no settings at all":             func(s *argon2Settings) { *s = argon2Settings{} },
	} {
		t.Run(name, func(t *testing.T) {
			settings := newArgon2Settings()
			change(&settings)

			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			_, err := passphrase.key(settings)
			runtime.ReadMemStats(&after)

			if err == nil {
				t.Error("accepted")
			}
			if allocated := after.TotalAlloc - before.TotalAlloc; allocated > 1<<20 {
				t.Errorf("allocated %d bytes", allocated)
			}
		})
	}
}

func TestStrongestArgon2SettingsAreAccepted(t *testing.T) {
	settings := argon2Settings{memory: 1024 * 1024, passes: 12, threads: 16}
	if err := settings.check(); err != nil {
		t.Error(err)
	}
}

func TestOnlyOneKeyIsDerivedAtATime(t *testing.T) {
	passphrase, err := NewPassphrase("A quiet day at the farm")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error)
	go func() {
		_, err := passphrase.key(newArgon2Settings())
		done <- err
	}()
	for {
		select {
		case err := <-done:
			t.Fatalf("derived a key without taking the lock: %v", err)
		default:
		}
		if !deriving.TryLock() {
			break
		}
		deriving.Unlock()
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
