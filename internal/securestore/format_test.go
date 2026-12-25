package securestore

import (
	"encoding/hex"
	"encoding/json/v2"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// example returns a value from the format document. The values were made with Python, so matching
// them shows that other programs can read what this package writes.
func example(t *testing.T, name string) string {
	t.Helper()
	return strings.ReplaceAll(fromDocument(t, `(?m)^`+regexp.QuoteMeta(name)+` = (.*(?:\n  .*)*)$`), "\n  ", "")
}

func fromDocument(t *testing.T, pattern string) string {
	t.Helper()
	found := regexp.MustCompile(pattern).FindSubmatch(readFile(t, "../../docs/format.md"))
	if found == nil {
		t.Fatalf("docs/format.md has nothing that matches %s", pattern)
	}
	return string(found[1])
}

func exampleBytes(t *testing.T, name string) []byte {
	t.Helper()
	data, err := hex.DecodeString(example(t, name))
	if err != nil {
		t.Fatalf("example %q: %v", name, err)
	}
	return data
}

func exampleKey(t *testing.T, name string) key {
	t.Helper()
	return key{hide([32]byte(exampleBytes(t, name)))}
}

func TestJournalFromTheFormatDocumentOpens(t *testing.T) {
	paths := journalFrom(t, nil)
	changeDatabase(t, paths, fromDocument(t, "(?s)```sql\n(.*?)```"))
	for _, table := range []string{"keys_a", "keys_b"} {
		changeDatabase(t, paths, `INSERT INTO `+table+` VALUES (?, ?, NULL, ?, ?)`, example(t, "header"),
			exampleBytes(t, "locked with the passphrase key"), exampleBytes(t, "encrypted key slot body"), exampleBytes(t, "key slot checksum"))
	}
	id, attachment := ID(exampleBytes(t, "record identifier")), ID(exampleBytes(t, "attachment identifier"))
	changeDatabase(t, paths, `INSERT INTO records VALUES (?, ?), (?, ?), (?, ?)`, id[:], exampleBytes(t, "encrypted record"),
		attachment[:], exampleBytes(t, "encrypted attachment record"),
		exampleBytes(t, "identifier of the record with older keys"), exampleBytes(t, "encrypted record with older keys"))
	var record recordOf[storedFile]
	if err := json.Unmarshal([]byte(example(t, "attachment record")), &record); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(record.Content.path(paths.Attachments), exampleBytes(t, "file on disk"), 0o600); err != nil {
		t.Fatal(err)
	}
	changeDatabase(t, paths, `INSERT INTO top VALUES (?)`, exampleBytes(t, "encrypted top"))
	var groups []any
	for number := range 256 {
		// The document shows only the group that is not empty.
		sealed := exampleKey(t, "summary key").seal(groupPlace(byte(number)), []byte(`{"version":2,"items":[]}`))
		if number == 32 {
			sealed = exampleBytes(t, "encrypted group 32")
		}
		groups = append(groups, number, sealed)
	}
	changeDatabase(t, paths, `INSERT INTO groups VALUES (?, ?)`+strings.Repeat(`, (?, ?)`, 255), groups...)

	store := openJournal(t, paths, newPassphrase(t, example(t, "passphrase")))
	if got := store.JournalID().String(); !strings.Contains(example(t, "header"), got) {
		t.Errorf("journal %s", got)
	}
	if got := store.ContentVersion(); got != (ContentVersion{1, "1.0.0"}) || !store.LastChange().Equal(testTime) {
		t.Errorf("content version %v, last changed at %v", got, store.LastChange())
	}
	want := map[ID]string{{}: testTime.UTC().String(), id: `3 "2026-12-24" {"text":"A quiet day."}`}
	if got := everything(t, store); !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	checkContent(t, store, attachment, []byte(example(t, "content")))
	if damage := slices.Concat(damageOf(store), fullCheck(t, store)); damage != nil {
		t.Errorf("damage %q", damage)
	}
	if keys, err := store.OlderKeyIDs(); err != nil || len(keys) != 1 || keys[0].String() != example(t, "identifier of the older master key") {
		t.Errorf("older keys %v, %v", keys, err)
	}
	older := pathsIn(t.TempDir())
	if err := createWith(older, exampleKey(t, "older master key")); err != nil {
		t.Fatal(err)
	}
	openCopyOf(t, older, store)
	save(t, store, NewID(), "still works")
}

type recordOf[T any] struct {
	Version     int64      `json:"version"`
	Type        recordType `json:"type"`
	Description string     `json:"description"`
	Content     T          `json:"content"`
}

func TestStoredJSONMatchesTheFormatDocument(t *testing.T) {
	for name, value := range map[string]any{
		"header":                 &header{},
		"key slot body":          &keySlotBody{},
		"record":                 &storedRecord{},
		"group 32":               &group{},
		"top":                    &top{},
		"attachment record":      &recordOf[storedFile]{},
		"record with older keys": &recordOf[olderKeys]{},
	} {
		if err := json.Unmarshal([]byte(example(t, name)), value); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if got, err := json.Marshal(value); err != nil || string(got) != example(t, name) {
			t.Errorf("%s is written as %s, %v", name, got, err)
		}
	}
}
