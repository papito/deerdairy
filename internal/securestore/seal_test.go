package securestore

import (
	"bytes"
	"testing"
)

func TestSealedPieceOpensOnlyWithItsKeyInItsPlace(t *testing.T) {
	right, id := newKey(), NewID()
	text := []byte("A quiet day.")

	for name, test := range map[string]struct {
		sealed, opened place
		key            key
		wantOpen       bool
	}{
		"same key and record":               {recordPlace(id), recordPlace(id), right, true},
		"another key":                       {recordPlace(id), recordPlace(id), newKey(), false},
		"another record":                    {recordPlace(id), recordPlace(NewID()), right, false},
		"another kind, same identifier":     {recordPlace(id), place{"other", [][]byte{id[:]}}, right, false},
		"same group":                        {groupPlace(7), groupPlace(7), right, true},
		"another group":                     {groupPlace(7), groupPlace(8), right, false},
		"top":                               {topPlace(), topPlace(), right, true},
		"a group in place of the top":       {groupPlace(0), topPlace(), right, false},
		"the top in place of a group":       {topPlace(), groupPlace(0), right, false},
		"locked for the other secret":       {passphrasePlace(text), recoveryPlace(text), right, false},
		"locked under a changed header":     {passphrasePlace(text), passphrasePlace(text[1:]), right, false},
		"the boundary between fields moved": {place{"other", [][]byte{{1, 2}, {3}}}, place{"other", [][]byte{{1}, {2, 3}}}, right, false},
		"the kind runs into the field":      {place{"other", [][]byte{{'x', 1}}}, place{"otherx", [][]byte{{1}}}, right, false},
		"an empty field left out":           {place{"other", [][]byte{{1}, {}}}, place{"other", [][]byte{{1}}}, right, false},
	} {
		t.Run(name, func(t *testing.T) {
			opened, err := test.key.open(test.opened, right.seal(test.sealed, text))
			if (err == nil) != test.wantOpen {
				t.Fatalf("opened: %v, error: %v", err == nil, err)
			}
			if test.wantOpen && !bytes.Equal(opened, text) {
				t.Errorf("opened as %q", opened)
			}
		})
	}
}

func TestChangedPieceIsRefused(t *testing.T) {
	k, p := newKey(), recordPlace(NewID())
	sealed := k.seal(p, []byte("A quiet day."))

	for i := range sealed {
		changed := bytes.Clone(sealed)
		changed[i] ^= 1
		if _, err := k.open(p, changed); err == nil {
			t.Errorf("opened with byte %d changed", i)
		}
		if _, err := k.open(p, sealed[:i]); err == nil {
			t.Errorf("opened when cut to %d bytes", i)
		}
	}
	if _, err := k.open(p, append(sealed, 0)); err == nil {
		t.Error("opened with a byte added")
	}
}

func TestSealingTwiceGivesDifferentBytes(t *testing.T) {
	k, p := newKey(), topPlace()
	if bytes.Equal(k.seal(p, nil), k.seal(p, nil)) {
		t.Error("the same bytes twice, so the nonce was used again")
	}
}

func TestSealingWithoutAKindPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("sealed a piece that could be moved anywhere")
		}
	}()
	newKey().seal(place{}, nil)
}

func TestPiecesMatchTheFormatDocument(t *testing.T) {
	master := exampleBytes(t, "master key")
	for name, p := range map[string]purpose{
		"record key":  forRecords,
		"summary key": forSummary,
	} {
		if derived := derive(master, p); derived.value() != exampleKey(t, name).value() {
			t.Errorf("%s: got %x", name, derived.value())
		}
	}

	record := recordPlace(ID(exampleBytes(t, "record identifier")))
	for name, p := range map[string]place{
		"record": record,
		"group":  groupPlace(7),
		"top":    topPlace(),
	} {
		if got := p.context(); !bytes.Equal(got, exampleBytes(t, name)) {
			t.Errorf("associated data of %s: got %x", name, got)
		}
	}
	opened, err := derive(master, forRecords).open(record, exampleBytes(t, "encrypted piece"))
	if err != nil || string(opened) != "A quiet day." {
		t.Errorf("encrypted piece: got %q, %v", opened, err)
	}
}
