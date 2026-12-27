// Package formattest compares what the app stores with the list of fields that belongs to the content version.
package formattest

import (
	"cmp"
	"encoding"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Fields are those of each JSON object in a journal, by the name of the object. "a.b" is the field b of the objects in the field a.
type Fields map[string][]string

// Sample is the newest sample journal, with the list of its fields. Older ones belong to earlier content versions.
type Sample struct {
	Version  int
	Database string
	Storage  Fields `json:"storage"` // of the objects that securestore writes
	Content  Fields `json:"content"` // of the records, by their kind
}

func NewestSample(t *testing.T) (newest Sample) {
	t.Helper()
	const samples = "../../docs/format/sample-journals"
	folders, err := os.ReadDir(samples)
	if err != nil {
		t.Fatal(err)
	}
	for _, folder := range folders {
		version, err := strconv.Atoi(folder.Name())
		if err != nil {
			t.Fatal(err)
		}
		newest.Version = max(newest.Version, version)
	}
	folder := filepath.Join(samples, strconv.Itoa(newest.Version))
	content, err := os.ReadFile(filepath.Join(folder, "fields.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(content, &newest); err != nil {
		t.Fatal(err)
	}
	newest.Database = filepath.Join(folder, "journal", "journal.db")
	return newest
}

func Check(t *testing.T, got, listed Fields) {
	t.Helper()
	for name := range got {
		if _, found := listed[name]; !found {
			t.Errorf("%q is not in the list of stored fields", name)
		}
	}
	for name, want := range listed {
		if got, want := sorted(got[name]), sorted(want); !slices.Equal(got, want) {
			t.Errorf("%q has the fields %q, but the list has %q: see \"Changing the format\" in docs/format.md", name, got, want)
		}
	}
}

func sorted(names []string) []string { return slices.Compact(slices.Sorted(slices.Values(names))) }

// OfStruct also returns the fields that are left out while they are zero.
func OfStruct(value any) []string { return fieldsOf(reflect.TypeOf(value)) }

func fieldsOf(structure reflect.Type) (names []string) {
	for field := range structure.Fields() {
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if name == "-" {
			continue
		}
		name = cmp.Or(name, field.Name)
		inner := field.Type
		for inner.Kind() == reflect.Slice || inner.Kind() == reflect.Array || inner.Kind() == reflect.Pointer {
			inner = inner.Elem()
		}
		if inner.Kind() != reflect.Struct || inner.Implements(reflect.TypeFor[encoding.TextMarshaler]()) {
			names = append(names, name)
			continue
		}
		prefix := ""
		if !field.Anonymous {
			names, prefix = append(names, name), name+"."
		}
		for _, name := range fieldsOf(inner) {
			names = append(names, prefix+name)
		}
	}
	return names
}

// OfJSON returns the fields that at least one of the objects has.
func OfJSON(t *testing.T, objects ...[]byte) (names []string) {
	t.Helper()
	for _, object := range objects {
		var fields map[string]jsontext.Value
		if err := json.Unmarshal(object, &fields); err != nil {
			t.Fatal(err)
		}
		for name, value := range fields {
			names = append(names, name)
			var inner []jsontext.Value
			if json.Unmarshal(value, &inner) != nil {
				inner = []jsontext.Value{value}
			}
			for _, value := range inner {
				if value.Kind() == jsontext.KindBeginObject {
					for _, field := range OfJSON(t, value) {
						names = append(names, name+"."+field)
					}
				}
			}
		}
	}
	return names
}
