package securestore

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

var (
	testVersion   = ContentVersion{Number: 3, OldestApp: "1.2.0"}
	newestVersion = ContentVersion{Number: 4, OldestApp: "1.3.0"} // the newest that the tests open
	testTime      = time.Date(2026, 12, 24, 21, 15, 0, 0, time.FixedZone("", -5*60*60))
)

func pathsIn(folder string) Paths {
	return Paths{
		Database:    filepath.Join(folder, "journal", "journal.db"),
		Attachments: filepath.Join(folder, "journal", "attachments"),
	}
}

// Making a key from a passphrase is slow, so most tests use copies of a journal that opens only with
// this recovery key.
var (
	sampleKey     = must(ParseRecoveryKey("VT9C-960W-YZZG-D1QQ-NQBC-8KF0-DZ0N"))
	sampleJournal = sync.OnceValues(func() ([]byte, error) {
		folder, err := os.MkdirTemp("", "")
		if err != nil {
			return nil, err
		}
		defer func() { _ = os.RemoveAll(folder) }()
		if err := createSample(pathsIn(folder)); err != nil {
			return nil, err
		}
		return os.ReadFile(pathsIn(folder).Database)
	})
)

func createSample(paths Paths) error {
	master := newKey()
	slot, err := newKeySlot(NewID(), master, newArgon2Settings(), newKey(), sampleKey.publicKey(), testVersion)
	if err != nil {
		return err
	}
	return create(context.Background(), paths, slot, master.derive(forSummary), testTime)
}

func newJournal(t *testing.T) Paths {
	t.Helper()
	database, err := sampleJournal()
	if err != nil {
		t.Fatal(err)
	}
	return journalFrom(t, database)
}

func journalFrom(t *testing.T, database []byte) Paths {
	t.Helper()
	paths := pathsIn(t.TempDir())
	if err := os.MkdirAll(paths.Attachments, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.Database, database, 0o600); err != nil {
		t.Fatal(err)
	}
	return paths
}

func openJournal(t *testing.T, paths Paths, secret Secret) *Store {
	t.Helper()
	store, err := Open(t.Context(), paths, secret, newestVersion)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeStore(t, store) })
	return store
}

func closeStore(t *testing.T, store *Store) {
	t.Helper()
	if err := store.Close(); err != nil {
		t.Error(err)
	}
}

func newPassphrase(t *testing.T, text string) Passphrase {
	t.Helper()
	passphrase, err := NewPassphrase(text)
	if err != nil {
		t.Fatal(err)
	}
	return passphrase
}

func TestJournalOpensOnlyWithItsSecrets(t *testing.T) {
	passphrase, recoveryKey := newPassphrase(t, "A quiet day at the farm"), NewRecoveryKey()

	for name, test := range map[string]struct {
		recoveryKey  *RecoveryKey
		right, wrong []Secret
	}{
		"with a recovery key": {
			&recoveryKey,
			[]Secret{passphrase, recoveryKey},
			[]Secret{newPassphrase(t, "A quiet day at the Farm"), NewRecoveryKey()},
		},
		"without a recovery key": {
			nil,
			[]Secret{passphrase},
			[]Secret{recoveryKey},
		},
	} {
		t.Run(name, func(t *testing.T) {
			paths := pathsIn(t.TempDir())
			created, err := Create(t.Context(), paths, passphrase, test.recoveryKey, testVersion, testTime)
			if err != nil {
				t.Fatal(err)
			}
			id := created.JournalID()
			if id == (ID{}) {
				t.Error("the journal has no identifier")
			}
			closeStore(t, created)

			for _, secret := range test.right {
				store := openJournal(t, paths, secret)
				if store.JournalID() != id || store.ContentVersion() != testVersion || !store.LastChange().Equal(testTime) {
					t.Errorf("opened with %T as %v, %v, %v", secret, store.JournalID(), store.ContentVersion(), store.LastChange())
				}
				closeStore(t, store)
			}
			for _, secret := range test.wrong {
				if _, err := Open(t.Context(), paths, secret, newestVersion); !errors.Is(err, ErrWrongSecret) {
					t.Errorf("wrong %T: %v", secret, err)
				}
			}
			if header, err := Inspect(paths); err != nil || header.JournalID != id {
				t.Errorf("inspected as %v, %v", header, err)
			}
		})
	}
}

func TestNewerFormatIsRefusedWithoutASecret(t *testing.T) {
	paths := newJournal(t)
	// A later format can add columns and header fields, so only the rules that stay the same are used here.
	header := `{"journal":7,"formatVersion":2,"oldestAppVersion":"4.1.0","cipher":"new"}`
	checksum := checksumOf([][]byte{[]byte(header), []byte("one"), nil, []byte("three"), []byte("four"), []byte("five")})
	changeDatabase(t, paths, `DROP TABLE keys_a; DROP TABLE keys_b; DROP TABLE records;
		CREATE TABLE keys_a (header TEXT, a BLOB, b BLOB, c BLOB, d BLOB, e BLOB, checksum BLOB);
		INSERT INTO keys_a VALUES (?, 'one', NULL, 'three', 'four', 'five', ?);
		CREATE TABLE keys_b AS SELECT * FROM keys_a`, header, checksum)
	before := readFile(t, paths.Database)

	_, inspectErr := Inspect(paths)
	_, openErr := Open(t.Context(), paths, sampleKey, newestVersion)
	for name, err := range map[string]error{"Inspect": inspectErr, "Open": openErr} {
		var newer *NewerVersionError
		if !errors.As(err, &newer) || newer.OldestApp != "4.1.0" {
			t.Errorf("%s: %v", name, err)
		}
	}
	if !bytes.Equal(readFile(t, paths.Database), before) {
		t.Error("the journal was changed")
	}
}

func TestNewerContentVersionIsRefusedWithoutChanges(t *testing.T) {
	older := ContentVersion{testVersion.Number - 1, "1.1.0"}
	open := map[string]func(paths Paths, version ContentVersion) (*Store, error){
		"Open": func(paths Paths, version ContentVersion) (*Store, error) {
			return Open(t.Context(), paths, sampleKey, version)
		},
		"OpenCopy": func(paths Paths, version ContentVersion) (*Store, error) {
			return OpenCopy(t.Context(), paths, sampleKey, version)
		},
	}
	for name, change := range map[string]string{
		"intact":                  ``,
		"with a damaged key slot": `DELETE FROM keys_a`, // otherwise, opening the journal would restore it
		"with a damaged record":   `UPDATE records SET data = x'00' WHERE substr(id, 1, 2) = x'0901'`,
		"with a broken database":  `PRAGMA secure_delete = ON; DELETE FROM records WHERE substr(id, 1, 2) = x'0901';` + losing("records", 1),
	} {
		t.Run(name, func(t *testing.T) {
			paths := journalWithFiles(t)
			changeDatabase(t, paths, change)
			folder := filepath.Dir(paths.Database)
			// Otherwise, opening the journal would remove what was left there.
			for _, folder := range []string{folder, paths.Attachments} {
				if err := os.WriteFile(filepath.Join(folder, NewID().String()+temporarySuffix), []byte("content"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			before := contentOfFolder(t, folder)
			for name, open := range open {
				store, err := open(paths, older)
				var newer *NewerVersionError
				if !errors.As(err, &newer) || newer.OldestApp != testVersion.OldestApp {
					t.Errorf("%s: %v", name, err)
				}
				if err == nil {
					closeStore(t, store)
				}
			}
			if !maps.Equal(contentOfFolder(t, folder), before) {
				t.Error("something was changed")
			}
			for name, open := range open {
				if store, err := open(paths, newestVersion); err != nil {
					t.Errorf("%s with a newer app: %v", name, err)
				} else {
					closeStore(t, store)
				}
			}
		})
	}
}

// Anyone can write a header with a matching checksum.
func TestHeaderIsCheckedBeforeItIsUsed(t *testing.T) {
	const valid = `{"journal":"606162636465666768696a6b6c6d6e6f","formatVersion":1,"oldestAppVersion":"1.0.0",` +
		`"salt":"404142434445464748494a4b4c4d4e4f","memory":262144,"passes":3,"threads":4}`
	for name, test := range map[string]struct{ old, new string }{
		"valid":                   {"", ""},
		"not JSON":                {"{", ""},
		"version with extra text": {`"1.0.0"`, `"1.0.0, get it at example.com"`},
		"text as newer version":   {`1,"oldestAppVersion":"1.0.0"`, `2,"oldestAppVersion":"get it at example.com"`},
		"format 0":                {`"formatVersion":1`, `"formatVersion":0`},
		"no format":               {`"formatVersion":1,`, ``},
		"short identifier":        {`"6061`, `"`},
		"short salt":              {`"4041`, `"`},
		"weak settings":           {`262144`, `1024`},
		"excessive settings":      {`262144`, `99999999`},
	} {
		t.Run(name, func(t *testing.T) {
			paths := newJournal(t)
			header := strings.Replace(valid, test.old, test.new, 1)
			for _, table := range []string{"keys_a", "keys_b"} {
				changeDatabase(t, paths, `UPDATE `+table+` SET header = ?, by_passphrase = x'01', by_recovery_key = NULL, body = x'02', checksum = ?`,
					header, checksumOf([][]byte{[]byte(header), {1}, nil, {2}}))
			}
			_, err := Inspect(paths)
			if name == "valid" && err != nil || name != "valid" && !errors.Is(err, ErrKeySlotsDamaged) {
				t.Errorf("got %v", err)
			}
		})
	}
}

// Making the key takes a lot of time and memory.
func TestPassphraseKeyIsMadeOnceForBothKeySlots(t *testing.T) {
	settings := newArgon2Settings()
	slot, err := newKeySlot(NewID(), newKey(), settings, newKey(), nil, testVersion)
	if err != nil {
		t.Fatal(err)
	}
	unlock := newPassphrase(t, "A quiet day at the farm").unlocker()
	if _, err := unlock(slot); !errors.Is(err, ErrWrongSecret) {
		t.Fatal(err)
	}

	deriving.Lock()
	defer deriving.Unlock()
	done := make(chan error)
	go func() {
		_, err := unlock(slot)
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, ErrWrongSecret) {
			t.Error(err)
		}
	case <-time.After(10 * time.Second):
		t.Error("the key is made again")
	}
}

func TestCreateNeverOverwrites(t *testing.T) {
	passphrase := newPassphrase(t, "Another quiet day")
	for name, test := range map[string]struct {
		content []byte
		want    error // nil for any error
	}{
		"a journal":     {must(sampleJournal()), ErrJournalExists},
		"another file":  {bytes.Repeat([]byte("Not a journal. "), 5000), nil},
		"a small file":  {[]byte("x"), nil},
		"another table": {otherDatabase(t), nil},
	} {
		t.Run(name, func(t *testing.T) {
			paths := journalFrom(t, test.content)
			_, err := Create(t.Context(), paths, passphrase, nil, testVersion, testTime)
			if err == nil || test.want != nil && !errors.Is(err, test.want) {
				t.Errorf("got %v, want %v", err, test.want)
			}
			if !bytes.Equal(readFile(t, paths.Database), test.content) {
				t.Error("the file was changed")
			}
		})
	}
}

func TestOpeningWhatIsNotAJournal(t *testing.T) {
	for name, test := range map[string]struct {
		content []byte
		want    error
	}{
		"nothing":        {nil, ErrNotFound},
		"an empty file":  {[]byte{}, ErrNotFound},
		"another file":   {bytes.Repeat([]byte("Not a journal. "), 5000), ErrUnreadable},
		"a small file":   {[]byte("x"), ErrUnreadable},
		"another table":  {otherDatabase(t), ErrUnreadable},
		"half a journal": {must(sampleJournal())[:100_000], ErrUnreadable},
	} {
		t.Run(name, func(t *testing.T) {
			paths := pathsIn(t.TempDir())
			if test.content != nil {
				paths = journalFrom(t, test.content)
			}
			if _, err := Open(t.Context(), paths, sampleKey, newestVersion); !errors.Is(err, test.want) {
				t.Errorf("Open: got %v, want %v", err, test.want)
			}
			if _, err := Inspect(paths); !errors.Is(err, test.want) {
				t.Errorf("Inspect: got %v, want %v", err, test.want)
			}
			if test.content == nil {
				if _, err := os.Stat(paths.Database); err == nil {
					t.Error("opening made a file")
				}
			}
		})
	}
}

func TestJournalInAFolderWithAnUnusualName(t *testing.T) {
	names := []string{"100% & more", "a#b", "%41", "it's; --", "año 日記 🦌", " space"}
	if runtime.GOOS != "windows" {
		names = append(names, "what?mode=memory", `back\slash`, `"quoted"`)
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			folder := t.TempDir()
			t.Chdir(folder)
			copied := newJournal(t)
			if err := os.Mkdir(name, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(filepath.Dir(copied.Database), filepath.Join(name, "journal")); err != nil {
				t.Fatal(err)
			}

			store := openJournal(t, pathsIn(name), sampleKey)
			id := NewID()
			save(t, store, id, "found again")
			closeStore(t, store)

			store = openJournal(t, pathsIn(filepath.Join(folder, name)), sampleKey)
			if got := text(t, store, id); got != "found again" {
				t.Errorf("got %q", got)
			}
		})
	}
}

func TestDatabaseSettingsApply(t *testing.T) {
	store := openJournal(t, newJournal(t), sampleKey)
	want := map[string]string{
		"journal_mode":  "delete",
		"synchronous":   "3",
		"fullfsync":     "1",
		"secure_delete": "1",
		"temp_store":    "2",
		"page_size":     "32768",
	}
	check := func(t *testing.T) {
		for setting, want := range want {
			var got string
			if err := store.db.QueryRow("PRAGMA " + setting).Scan(&got); err != nil || got != want {
				t.Errorf("%s is %q, want %q (%v)", setting, got, want, err)
			}
		}
		if got := store.db.Stats().MaxOpenConnections; got != 1 {
			t.Errorf("up to %d connections, want 1", got)
		}
	}
	t.Run("after opening", check)

	// Stopping a statement halfway makes database/sql replace the connection.
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	if _, err := store.db.ExecContext(ctx, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n) SELECT count(*) FROM n`); err == nil {
		t.Fatal("the endless query ended")
	}
	t.Run("on a new connection", check)
}

func must[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}
	return value
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// changeDatabase changes the database without using the store.
func changeDatabase(t *testing.T, paths Paths, statements string, args ...any) {
	t.Helper()
	db, err := sql.Open("sqlite", paths.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec(statements, args...); err != nil {
		t.Fatal(err)
	}
}

// otherDatabase returns an SQLite file that is not a journal.
func otherDatabase(t *testing.T) []byte {
	t.Helper()
	paths := Paths{Database: filepath.Join(t.TempDir(), "other.db")}
	changeDatabase(t, paths, `CREATE TABLE other (value)`)
	return readFile(t, paths.Database)
}
