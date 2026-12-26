package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"golang.org/x/text/unicode/norm"
)

const reader = "docs/format/read_journal.py"

var python = os.Getenv("PYTHON")

func needPython(t *testing.T) {
	if python == "" {
		t.Skip("PYTHON is not set to a Python that has the packages in docs/format/requirements.txt")
	}
	readFile(t, reader) // so that go test does not reuse an old result after this file changes
}

func read(t *testing.T, secret string, arguments ...string) (output []byte, failure string) {
	t.Helper()
	var written, problems bytes.Buffer
	command := exec.CommandContext(t.Context(), python, append([]string{reader}, arguments...)...)
	command.Stdin, command.Stdout, command.Stderr = strings.NewReader(secret+"\n"), &written, &problems
	err := command.Run()
	if err == nil {
		return written.Bytes(), ""
	}
	message := problems.String()
	if written.Len() > 0 || message == "" || strings.Contains(message, "Traceback") {
		t.Errorf("%v: want only a short message, got the output %q and the message %q", err, &written, message)
	}
	return nil, err.Error() + ": " + message
}

func TestPythonReadsTheSample(t *testing.T) {
	needPython(t)
	current, older := filepath.Join(folder, "journal"), filepath.Join(folder, "older-copy")
	saved := filepath.Join(t.TempDir(), "saved")
	for name, test := range map[string]struct {
		secret    string
		arguments []string
		want      contents
	}{
		"with the passphrase":                           {secrets.Passphrase, []string{current}, journal},
		"with the accents typed as separate characters": {norm.NFD.String(secrets.Passphrase), []string{current}, journal},
		"with the recovery key":                         {secrets.RecoveryKey, []string{"--recovery-key", "--save-files", saved, current}, journal},
		"older copy with its passphrase":                {secrets.OlderPassphrase, []string{older}, olderCopy},
		"older copy with a key the journal keeps":       {secrets.Passphrase, []string{"--older-copy", older, current}, olderCopy},
	} {
		t.Run(name, func(t *testing.T) {
			output, failure := read(t, test.secret, test.arguments...)
			if failure != "" {
				t.Fatal(failure)
			}
			checkSame(t, output, test.want)
		})
	}
	for _, f := range journal.Files {
		if !bytes.Equal(readFile(t, filepath.Join(saved, f.ID.String())), f.content) {
			t.Errorf("the saved file %s differs from the original", f.ID)
		}
	}
}

func TestPythonRefusesWrongSecrets(t *testing.T) {
	needPython(t)
	for name, test := range map[string]struct {
		secret    string
		arguments []string
	}{
		"wrong passphrase":      {secrets.OlderPassphrase, nil},
		"wrong recovery key":    {"0000-0000-0000-0000-0000-0000-0000", []string{"--recovery-key"}},
		"mistyped recovery key": {secrets.RecoveryKey[1:], []string{"--recovery-key"}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, failure := read(t, test.secret, append(test.arguments, filepath.Join(folder, "journal"))...); failure == "" {
				t.Error("the journal opened with a wrong secret")
			}
		})
	}
}

func TestPythonNoticesAChangedByte(t *testing.T) {
	needPython(t)
	copied := t.TempDir()
	if err := os.CopyFS(copied, os.DirFS(filepath.Join(folder, "journal"))); err != nil {
		t.Fatal(err)
	}
	withoutReplaceable := journal
	withoutReplaceable.Files = slices.DeleteFunc(slices.Clone(journal.Files), func(f file) bool { return f.Replaceable })
	noticed := func(t *testing.T, path string, position int) bool {
		t.Helper()
		original := readFile(t, path)
		changed := bytes.Clone(original)
		changed[position] ^= 1
		if err := os.WriteFile(path, changed, 0o600); err != nil {
			t.Fatal(err)
		}
		output, failure := read(t, secrets.RecoveryKey, "--recovery-key", copied)
		if err := os.WriteFile(path, original, 0o600); err != nil {
			t.Fatal(err)
		}
		if failure != "" || reflect.DeepEqual(parsed(t, output), parsed(t, withoutReplaceable)) {
			return true
		}
		checkSame(t, output, journal)
		return false
	}

	files, err := filepath.Glob(filepath.Join(copied, "attachments", "*"))
	if err != nil || len(files) != len(journal.Files) {
		t.Fatalf("got the files %q, want %d (%v)", files, len(journal.Files), err)
	}
	for _, path := range files {
		if !noticed(t, path, len(readFile(t, path))/2) {
			t.Errorf("a change in a file of %d bytes was not noticed", len(readFile(t, path)))
		}
	}
	// Not every change is noticed, because parts of the database are unused, and one damaged key slot does no harm. SQLite
	// fills a page from its end, so the changes are made there.
	database, count := filepath.Join(copied, "journal.db"), 0
	const step = 8192
	for end := step; end <= len(readFile(t, database)); end += step {
		if noticed(t, database, end-300) {
			count++
		}
	}
	if count < 3 {
		t.Errorf("only %d changes in the database were noticed, want at least 3", count)
	}
}
