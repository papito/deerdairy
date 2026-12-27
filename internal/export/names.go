package export

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

const (
	// Most file systems allow 255 bytes or UTF-16 units. The rest is for a number.
	longestName      = 240 // bytes
	longestExtension = 20
)

// Windows refuses these names, with or without an extension.
var reserved = regexp.MustCompile(`(?i)^(con|prn|aux|nul|conin\$|conout\$|(com|lpt)[0-9¹²³]) *(\.|$)`)

// SafeName changes a file name as little as possible to make it valid on Windows, macOS and Linux. It also replaces the invisible
// characters that change the direction of text, because they can make a program look like a photo.
func SafeName(name string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, strings.ToValidUTF8(name, "_"))
	stem, extension := splitName(name)
	for len(stem)+len(extension) > longestName {
		_, size := utf8.DecodeLastRuneInString(stem)
		stem = stem[:len(stem)-size]
	}
	// Windows removes dots and spaces from the end of a name.
	name = strings.TrimRight(stem+extension, ". ")
	if name == "" || reserved.MatchString(name) {
		name = "_" + name
	}
	return name
}

// EncodeName encodes a file name for an address. Nothing in the result has a meaning in Markdown or HTML.
func EncodeName(name string) string { return strings.ReplaceAll(url.QueryEscape(name), "+", "%20") }

func splitName(name string) (stem, extension string) {
	if dot := strings.LastIndexByte(name, '.'); dot > 0 && len(name)-dot <= longestExtension {
		return name[:dot], name[dot:]
	}
	return name, ""
}

// names makes sure that no two files in a folder get the same name. It counts how often each name was wanted, by its key.
type names map[string]int

// nameKey is the same for most names that mean the same file on Windows or macOS, which ignore capitals and how accents are encoded.
func nameKey(name string) string { return norm.NFC.String(cases.Fold().String(norm.NFC.String(name))) }

// take returns a safe name that no other file has, with a number before the extension if needed.
func (n names) take(wanted string) string {
	name := SafeName(wanted)
	stem, extension := splitName(name)
	for {
		n[nameKey(name)]++
		number := n[nameKey(name)]
		if number == 1 {
			return name
		}
		numbered := fmt.Sprintf("%s (%d)%s", stem, number, extension)
		if n[nameKey(numbered)] == 0 {
			n[nameKey(numbered)] = 1
			return numbered
		}
	}
}

// create makes a file with a name from take. File systems disagree about which names are the same, so it tries names until one is free.
func (n names) create(folder, wanted string) (*os.File, error) {
	for {
		file, err := create(filepath.Join(folder, n.take(wanted)))
		if !errors.Is(err, fs.ErrExist) {
			return file, err
		}
	}
}
