package securestore

import (
	"encoding/hex"
	"os"
	"regexp"
	"strings"
	"testing"
)

// example returns a value from the format document. The values were made with Python, so matching
// them shows that other programs can read what this package writes.
func example(t *testing.T, name string) string {
	t.Helper()
	document, err := os.ReadFile("../../docs/format.md")
	if err != nil {
		t.Fatal(err)
	}
	line := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(name) + ` = (.*(?:\n  .*)*)$`).FindSubmatch(document)
	if line == nil {
		t.Fatalf("docs/format.md has no example named %q", name)
	}
	return strings.ReplaceAll(string(line[1]), "\n  ", "")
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
