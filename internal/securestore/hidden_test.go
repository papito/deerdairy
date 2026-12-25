package securestore

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

type otherContent struct{ Hidden[string] }

func TestSecretsPrintAsHidden(t *testing.T) {
	passphrase, err := NewPassphrase("A quiet day at the farm")
	if err != nil {
		t.Fatal(err)
	}
	recoveryKey, k := NewRecoveryKey(), newKey()
	damage := Damage{PartRecord, Changed, NewID(), hide("2026-12-24")}
	file := File{hide(fileFields{NewID(), typeFile, "a photo", storedFile{"lake.jpg", "image/jpeg", 5, hexBytes("sum"), NewID(), hexBytes("key")}})}
	record := Record{hide(recordFields{NewID(), storedRecord{1, typeRecord, "2026-12-24", quoted("A quiet day.")}})}

	for name, test := range map[string]struct{ secret, raw any }{
		"passphrase":     {passphrase, passphrase.value()},
		"recovery key":   {recoveryKey, recoveryKey.value()},
		"encryption key": {k, k.value()},
		"record":         {record, record.value()},
		"damage":         {damage, damage.value()},
		"file":           {file, file.value()},
		"new file":       {&NewFile{file.hidden, nil}, file.value()},
		"other content":  {otherContent{Hide("A quiet day.")}, "A quiet day."},
		"file reader":    {&FileReader{File: file, rest: []byte("content")}, file.value()},
	} {
		t.Run(name, func(t *testing.T) {
			type holder struct{ Exported, unexported any }
			held := holder{test.secret, test.secret}

			for _, verb := range "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ" {
				for _, flag := range []string{"", "+", "#"} {
					format := "%" + flag + string(verb)
					// fmt does not call Format for %T, %p and %w. What they print is checked below.
					if got := fmt.Sprintf(format, test.secret); got != "[hidden]" && !strings.ContainsRune("Tpw", verb) {
						t.Errorf("%s printed %s", format, got)
					}
					for _, value := range []any{test.secret, held} {
						got := fmt.Sprintf(format, value)
						if strings.Contains(got, fmt.Sprintf(format, test.raw)) || strings.Contains(got, fmt.Sprint(test.raw)) {
							t.Errorf("%s of a %T printed %s", format, value, got)
						}
					}
				}
			}

			var text, asJSON bytes.Buffer
			slog.New(slog.NewTextHandler(&text, nil)).Info("test", "secret", test.secret, "held", held)
			slog.New(slog.NewJSONHandler(&asJSON, nil)).Info("test", "secret", test.secret, "held", held)
			for line, want := range map[string]string{text.String(): "secret=[hidden]", asJSON.String(): `"secret":"[hidden]"`} {
				if !strings.Contains(line, want) || strings.Contains(line, fmt.Sprint(test.raw)) {
					t.Errorf("logged %s", line)
				}
			}
		})
	}
}

func TestHiddenValueCanBeRevealed(t *testing.T) {
	if got := Hide("A quiet day.").Reveal(); got != "A quiet day." {
		t.Errorf("got %q", got)
	}
	if got := (Hidden[string]{}).Reveal(); got != "" {
		t.Errorf("got %q without a value", got)
	}
}

func TestHiddenValueCanBeReadFromJSON(t *testing.T) {
	var read struct {
		Text   Hidden[string]
		Number Hidden[int]
	}
	if err := json.Unmarshal([]byte(`{"Text":"A quiet day.","Number":5}`), &read); err != nil {
		t.Fatal(err)
	}
	if read.Text.Reveal() != "A quiet day." || read.Number.Reveal() != 5 {
		t.Errorf("got %q and %d", read.Text.Reveal(), read.Number.Reveal())
	}
	if err := json.Unmarshal([]byte(`{"Text":5}`), &read); err == nil {
		t.Error("a number was accepted as text")
	}
}
