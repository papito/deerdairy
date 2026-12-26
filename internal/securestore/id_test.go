package securestore_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/papito/deerdairy/internal/securestore"
)

func TestNewIDPrintsAndParsesBack(t *testing.T) {
	id := securestore.NewID()

	text := id.String()
	if !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(text) {
		t.Errorf("printed as %q, want 32 lowercase hex digits", text)
	}

	parsed, err := securestore.ParseID(text)
	if err != nil {
		t.Fatal(err)
	}
	if parsed != id {
		t.Errorf("parsed %q as %v", text, parsed)
	}
}

func TestNewIDDoesNotRepeat(t *testing.T) {
	seen := make(map[securestore.ID]bool)
	for range 1000 {
		id := securestore.NewID()
		if seen[id] {
			t.Fatalf("%v was made twice", id)
		}
		seen[id] = true
	}
}

func TestParseIDRefusesBadInput(t *testing.T) {
	valid := "00112233445566778899aabbccddeeff"
	if _, err := securestore.ParseID(valid); err != nil {
		t.Fatal(err)
	}

	for name, text := range map[string]string{
		"empty":              "",
		"one byte too short": valid[2:],
		"one byte too long":  valid + "00",
		"odd length":         valid[1:],
		"not hex":            "zz" + valid[2:],
		"uppercase":          strings.ToUpper(valid),
		"surrounding space":  " " + valid + "\n",
	} {
		t.Run(name, func(t *testing.T) {
			if id, err := securestore.ParseID(text); err == nil {
				t.Errorf("%q was accepted as %v", text, id)
			}
		})
	}
}
