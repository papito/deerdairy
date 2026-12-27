package web

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"maps"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/securestore"
)

// secret is a token or one of the two secrets of a session.
type secret = securestore.Hidden[string]

func newSecret() secret {
	random := make([]byte, 32)
	rand.Read(random)
	return securestore.Hide(base64.RawURLEncoding.EncodeToString(random))
}

type hash [sha256.Size]byte

func hashOf(s secret) hash { return sha256.Sum256([]byte(s.Reveal())) }

// access is what a request must prove.
type access int

const (
	_           access = iota
	launchToken        // from the address of a new tab. It can be tried only once
	tabToken           // from the running file
	session            // either secret of a session
	fileAddress        // from addressesOf, as part of the path, because images and links cannot send a secret
	// limitedJournal is the second secret, which a session gets by unlocking the journal. It is also accepted if the journal
	// was unlocked with the recovery key and the new passphrase is not set yet.
	limitedJournal
	openJournal // the second secret, but only if no new passphrase is needed
)

const launchTime = time.Minute

// sessions knows secrets only by their hashes.
type sessions struct {
	now func() time.Time

	mu       sync.Mutex
	tab      hash
	launches map[hash]time.Time // when they expire
	started  map[hash]bool
	// The second secrets are independent of the first ones, because a duplicated tab shares only the first one. Each
	// belongs to one unlocking of the journal, and stops working for good when the journal is locked.
	unlocked   map[hash]*unlocking
	repeatable map[string]bool // identifiers of the accepted requests that came with one
}

type unlocking struct {
	*app.Handle
	// usedKey is the recovery key that unlocked the journal, until a new passphrase is set.
	usedKey *securestore.RecoveryKey

	addresses map[securestore.ID]secret // the random part of the address of each file
	files     map[hash]securestore.ID   // by address
}

func newSessions(now func() time.Time) (_ *sessions, tab secret) {
	tab = newSecret()
	return &sessions{now: now, tab: hashOf(tab), launches: make(map[hash]time.Time), started: make(map[hash]bool), unlocked: make(map[hash]*unlocking), repeatable: make(map[string]bool)}, tab
}

func (s *sessions) newLaunch() secret {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	maps.DeleteFunc(s.launches, func(_ hash, expires time.Time) bool { return !now.Before(expires) })
	token := newSecret()
	s.launches[hashOf(token)] = now.Add(launchTime)
	return token
}

// start returns the first secret of a new session.
func (s *sessions) start() secret {
	s.mu.Lock()
	defer s.mu.Unlock()
	first := newSecret()
	s.started[hashOf(first)] = true
	return first
}

// unlock returns a second secret. It works until the handle has ended. If usedKey is not nil, the session must set a new
// passphrase before it can do anything else.
func (s *sessions) unlock(handle *app.Handle, usedKey *securestore.RecoveryKey) secret {
	s.mu.Lock()
	defer s.mu.Unlock()
	maps.DeleteFunc(s.unlocked, func(_ hash, u *unlocking) bool { return u.Ended() })
	second := newSecret()
	s.unlocked[hashOf(second)] = &unlocking{Handle: handle, usedKey: usedKey, addresses: make(map[securestore.ID]secret), files: make(map[hash]securestore.ID)}
	if usedKey != nil {
		go func() {
			<-handle.End()
			s.forgetUsedKeys(handle)
		}()
	}
	return second
}

// usedKey returns nil if the session of an accepted request needs no new passphrase.
func (s *sessions) usedKey(r *http.Request) *securestore.RecoveryKey {
	hash, _ := givenHash(r)
	s.mu.Lock()
	defer s.mu.Unlock()
	if u := s.unlocked[hash]; u != nil {
		return u.usedKey
	}
	return nil
}

// addressesOf returns an address for each file, which works until the handle of the session ends. Until then, the session always
// gets the same address for the same file. The files do not have to exist.
func (s *sessions) addressesOf(r *http.Request, files []securestore.ID) ([]string, error) {
	hash, _ := givenHash(r)
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.unlocked[hash]
	if u == nil {
		return nil, errLocked
	}
	found := make([]string, len(files))
	for i, id := range files {
		address, known := u.addresses[id]
		if !known {
			address = newSecret()
			u.addresses[id], u.files[hashOf(address)] = address, id
		}
		found[i] = "/files/" + address.Reveal()
	}
	return found, nil
}

// file returns nil if no session has the address of the request.
func (s *sessions) file(r *http.Request) (*app.Handle, securestore.ID) {
	address := hashOf(securestore.Hide(r.PathValue("address")))
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, u := range s.unlocked {
		if id, found := u.files[address]; found && !u.Ended() {
			return u.Handle, id
		}
	}
	return nil, securestore.ID{}
}

// forgetUsedKeys must be called when a new passphrase was set, no matter in which session.
func (s *sessions) forgetUsedKeys(handle *app.Handle) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, u := range s.unlocked {
		if u.Handle == handle {
			u.usedKey = nil
		}
	}
}

func givenHash(r *http.Request) (_ hash, found bool) {
	given := r.Header["Authorization"]
	if len(given) != 1 {
		return hash{}, false
	}
	text, isBearer := strings.CutPrefix(given[0], "Bearer ")
	return hashOf(securestore.Hide(text)), isBearer
}

// isRepeated reports whether the browser sent a request again by itself, as Chromium does when a connection breaks. The first one
// may already have done its work, and then the answer to the second would be misleading. Call it after check: otherwise the
// first could be accepted, and the journal locked, between the two calls, and the second would be answered as refused.
func (s *sessions) isRepeated(r *http.Request, accepted bool) bool {
	id := r.Header.Get("Idempotency-Key")
	s.mu.Lock()
	defer s.mu.Unlock()
	if id != "" && accepted && !s.repeatable[id] {
		s.repeatable[id] = true
		return false
	}
	return s.repeatable[id]
}

// check returns the handle that belongs to a second secret or to the address of a file.
func (s *sessions) check(r *http.Request, needed access) (*app.Handle, error) {
	if needed == fileAddress {
		if handle, _ := s.file(r); handle != nil {
			return handle, nil
		}
		return nil, errUnauthorized
	}
	hash, found := givenHash(r)
	if !found {
		return nil, errUnauthorized
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var handle *app.Handle
	needsPassphrase := false
	if u := s.unlocked[hash]; u != nil {
		handle, needsPassphrase = u.Handle, u.usedKey != nil
	}
	isOpen := handle != nil && !handle.Ended()
	switch needed {
	case launchToken:
		expires, found := s.launches[hash]
		delete(s.launches, hash)
		if found && s.now().Before(expires) {
			return nil, nil
		}
	case tabToken:
		if hash == s.tab {
			return nil, nil
		}
	case session:
		if s.started[hash] || isOpen {
			return handle, nil
		}
	case limitedJournal, openJournal:
		if isOpen && needsPassphrase && needed == openJournal {
			return nil, errNoPassphrase
		} else if isOpen {
			return handle, nil
		} else if s.started[hash] {
			return nil, errLocked
		}
	}
	return nil, errUnauthorized
}
