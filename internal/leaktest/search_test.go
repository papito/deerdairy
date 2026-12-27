// Package leaktest uses the app with recognizable text, and searches every file that the app writes for it.
package leaktest

import (
	"bytes"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

// recognizable must be in every text that a test gives to the app. It has no capitals and no accents, because a search
// index can remove them.
const recognizable = "zugspitze"

// A recovery key cannot contain the recognizable text, so the search looks for these whole keys.
const (
	firstRecoveryKey  = "VT9C-960W-YZZG-D1QQ-NQBC-8KF0-DZ0N"
	secondRecoveryKey = "G89F-5S0M-JH0B-FSS6-GR1Z-16X2-R5ND"
)

type needle struct {
	name string
	data []byte
}

// needles are grouped by their first two bytes, so that one pass over the data finds all of them.
var needles = func() (grouped [1 << 16][]needle) {
	texts := map[string]string{"text": recognizable}
	for name, code := range map[string]string{"first recovery key": firstRecoveryKey, "second recovery key": secondRecoveryKey} {
		characters := strings.ReplaceAll(code, "-", "")
		data, err := base32.NewEncoding("0123456789ABCDEFGHJKMNPQRSTVWXYZ").WithPadding(base32.NoPadding).DecodeString(characters)
		if err != nil {
			panic(err)
		}
		texts[name] = code
		texts[name+" without dashes"] = characters
		texts[name+" as bytes"] = string(data[:16])
	}
	for name, text := range texts {
		for form, data := range forms(text) {
			start := binary.BigEndian.Uint16(data)
			grouped[start] = append(grouped[start], needle{name + form, data})
		}
	}
	return grouped
}()

func forms(text string) map[string][]byte {
	var wide, escaped, escapedUpper []byte
	for _, unit := range utf16.Encode([]rune(text)) {
		wide = binary.LittleEndian.AppendUint16(wide, unit)
		escaped = fmt.Appendf(escaped, `\u%04x`, unit)
		escapedUpper = fmt.Appendf(escapedUpper, `\u%04X`, unit)
	}
	found := map[string][]byte{
		"":                         []byte(text),
		" in UTF-16":               wide[:len(wide)-1], // without the last zero byte, this matches ASCII text in both byte orders
		" in JSON escapes":         escaped,
		" in capital JSON escapes": escapedUpper,
		" in hex":                  fmt.Appendf(nil, "%x", text),
		" in capital hex":          fmt.Appendf(nil, "%X", text),
		" as numbers":              bytes.Trim(fmt.Appendf(nil, "%d", []byte(text)), "[]"),
	}
	for offset := range 3 {
		encoded := base64.StdEncoding.EncodeToString(append(make([]byte, offset), text...))
		// The characters at the edges are left out, because they also depend on what is around the text.
		found[fmt.Sprintf(" in base64 at offset %d", offset)] = []byte(encoded[(offset*8+5)/6 : (offset+len(text))*8/6])
	}
	return found
}

func namesIn(data []byte) map[string]bool {
	found := make(map[string]bool)
	for i := range max(len(data)-1, 0) {
		for _, n := range needles[binary.BigEndian.Uint16(data[i:])] {
			if bytes.HasPrefix(data[i:], n.data) {
				found[n.name] = true
			}
		}
	}
	return found
}

// folderVariable is set only in the second process, which runs the same test again. It holds the folder to use.
const folderVariable = "LEAKTEST_FOLDER"

// watch calls use in a second process, and searches that process's folder again and again until it ends. The folder also
// holds its temporary files, its working folder and its output with the log. A test must do nothing but call watch, because
// the second process runs the whole test again.
func watch(t *testing.T, use func(t *testing.T, folder string), check func(found, searched map[string]bool)) {
	if folder := os.Getenv(folderVariable); folder != "" {
		use(t, folder)
		return
	}

	folder := t.TempDir()
	temporary, working := filepath.Join(folder, "temporary"), filepath.Join(folder, "working")
	program, programErr := os.Executable()
	output, err := os.Create(filepath.Join(folder, "output.txt"))
	if err := errors.Join(programErr, err, os.Mkdir(temporary, 0o700), os.Mkdir(working, 0o700)); err != nil {
		t.Fatal(err)
	}
	command := exec.CommandContext(t.Context(), program, "-test.run", "^"+t.Name()+"$")
	command.Dir, command.Stdout, command.Stderr = working, output, output
	command.Env = append(os.Environ(), folderVariable+"="+folder, "TMPDIR="+temporary, "TMP="+temporary, "TEMP="+temporary)
	// Files opened through a Root can still be renamed and deleted, even on Windows.
	root, err := os.OpenRoot(folder)
	if err := errors.Join(err, command.Start()); err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { ended <- command.Wait() }()

	found, searched := make(map[string]bool), make(map[string]bool)
	search := func() error {
		var problems []error
		_ = fs.WalkDir(root.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
			var content []byte
			if err == nil && entry.Type().IsRegular() {
				if content, err = fs.ReadFile(root.FS(), path); err == nil {
					searched[path] = true
				}
			}
			problems = append(problems, err)
			for name := range namesIn(append([]byte(path+"\n"), content...)) {
				found[path+": "+name] = true
			}
			return nil
		})
		return errors.Join(problems...)
	}
	for running := true; running; {
		_, err := root.Stat(searchRequest)
		// Files can disappear during this search, so its errors do not count. Only the last search must succeed.
		_ = search()
		if err == nil {
			_ = root.Remove(searchRequest)
		}
		select {
		case err := <-ended:
			running = false
			if err := errors.Join(err, search(), root.Close(), output.Close()); err != nil {
				log, _ := os.ReadFile(output.Name())
				t.Fatalf("%v\n%s", err, log)
			}
		default:
		}
	}
	check(found, searched)
}

const searchRequest = "search-now"

// awaitSearch waits until everything has been searched as it is now.
func awaitSearch(t *testing.T, folder string) {
	t.Helper()
	request := filepath.Join(folder, searchRequest)
	// Windows denies access to a file that was removed while someone still had it open.
	denied := func(err error) bool { return errors.Is(err, fs.ErrPermission) }
	err := os.WriteFile(request, nil, 0o600)
	for deadline := time.Now().Add(20 * time.Second); denied(err) && time.Now().Before(deadline); err = os.WriteFile(request, nil, 0o600) {
		time.Sleep(time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(20 * time.Second); err == nil || denied(err) && time.Now().Before(deadline); _, err = os.Stat(request) {
		time.Sleep(time.Millisecond)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
}

func TestSearchFindsRecognizableTextInEveryForm(t *testing.T) {
	const text = "The view from the " + recognizable + " is wonderful."
	utf16BE := "\x00" + strings.Join(strings.Split(text, ""), "\x00")
	for _, test := range []struct{ want, data string }{
		{"text", text},
		{"text in UTF-16", utf16BE},
		{"text in UTF-16", utf16BE[1:] + "\x00"},
		{"text in JSON escapes", `"\u007a\u0075\u0067\u0073\u0070\u0069\u0074\u007a\u0065"`},
		{"text in capital JSON escapes", `"\u007A\u0075\u0067\u0073\u0070\u0069\u0074\u007A\u0065"`},
		{"text in hex", "207a7567737069747a6520"},
		{"text in capital hex", "207A7567737069747A6520"},
		{"text as numbers", fmt.Sprintf("%d", []byte(text))},
		{"text in base64 at offset 0", base64.StdEncoding.EncodeToString([]byte(text))},
		{"text in base64 at offset 1", base64.StdEncoding.EncodeToString([]byte("." + text))},
		{"text in base64 at offset 2", base64.StdEncoding.EncodeToString([]byte(".." + text))},
	} {
		if got := slices.Collect(maps.Keys(namesIn([]byte(test.data)))); !slices.Equal(got, []string{test.want}) {
			t.Errorf("found %q, want %q", got, test.want)
		}
	}
}

func TestLeaksAreFoundInFilesNamesAndOutput(t *testing.T) {
	watch(t, func(t *testing.T, folder string) {
		temporary, err := os.CreateTemp("", "")
		if err != nil {
			t.Fatal(err)
		}
		_, err = temporary.WriteString(recognizable)
		awaitSearch(t, folder)
		_ = os.Remove(temporary.Name()) // Windows cannot delete a file that is still open
		if found := temporaryFiles(); len(found) != 1 || string(found[0]) != recognizable {
			t.Errorf("found %d temporary files, want the one that is open", len(found))
		}
		err = errors.Join(err, temporary.Close())
		_ = os.Remove(temporary.Name())
		if err := errors.Join(err,
			os.WriteFile("notes.txt", []byte(firstRecoveryKey), 0o600),
			os.Mkdir(filepath.Join(folder, recognizable), 0o700),
		); err != nil {
			t.Fatal(err)
		}
		fmt.Println(secondRecoveryKey)
	}, func(found, _ map[string]bool) {
		var places []string
		for place := range found {
			places = append(places, regexp.MustCompile(`^(temporary/)\d+`).ReplaceAllString(place, "$1*"))
		}
		slices.Sort(places)
		want := []string{"output.txt: second recovery key", "temporary/*: text", "working/notes.txt: first recovery key", recognizable + ": text"}
		if !slices.Equal(places, want) {
			t.Errorf("found %q, want %q", places, want)
		}
	})
}
