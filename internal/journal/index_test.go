package journal_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

// keepIndex returns a function that waits until the index has stopped.
func (d *desk) keepIndex(ctx context.Context) (stopped func() error) {
	result := make(chan error, 1)
	go func() { result <- d.KeepIndex(ctx) }()
	return func() error {
		d.Helper()
		select {
		case err := <-result:
			return err
		case <-time.After(30 * time.Second):
			d.Fatal("the index does not stop")
			return nil
		}
	}
}

func (d *desk) awaitIndex() {
	d.Helper()
	select {
	case <-d.Indexed():
	case <-time.After(30 * time.Second):
		d.Fatal("the index is not ready")
	}
}

// asPhrase finds words that follow each other, the last of which can be the beginning of a longer one.
func asPhrase(words string) string { return `"` + words }

// inAnyForm finds whole words, because of the punctuation at the end.
func inAnyForm(words string) string { return words + "." }

func TestIndexHasTheWordsThatAReaderSees(t *testing.T) {
	type sought struct{ found, inAnyForm, notFound []string }
	tests := map[string]sought{
		"We were **run**ning, *fast*.":                 {found: []string{"runn", "WERE running", "running, fast"}, inAnyForm: []string{"runs fast"}, notFound: []string{"unning", "fast running"}},
		"Café, Łódź, Straße, Việt, cafe\u0301s":        {found: []string{"cafe", "CAFÉ lodz", "strasse viet", "cafés"}, inAnyForm: []string{"café", "łódź"}},
		"[the lake](https://example.com \"title\")":    {found: []string{"lake"}, notFound: []string{"example", "title"}},
		"<https://swans.example> &amp; `a_code`":       {found: []string{"swans.example & a", "code"}},
		"<div>shown as text\n\n```go\nfunc main()":     {found: []string{"div shown", "func"}, notFound: []string{"go"}},
		"<!-- a comment\nends here -->":                {found: []string{"comment ends here"}},
		"# One\n\nTwo\n- three\n- four\\\nfive  \nsix": {found: []string{"two", "four five six"}, notFound: []string{"one two", "two three", "three four"}},
		"I don\u2019t like soft\u00adly 3.5 €":         {found: []string{"don't", "softly", "3.5"}},
		"昨日は東京タワーに行った":                                 {found: []string{"た", "ﾀﾜｰ"}, notFound: []string{"京東", "東タワー", "東京 行"}},
		"我在北京用iPhone１５拍照":                              {found: []string{"北京", "iphone15", "用iPhone"}, notFound: []string{"北用"}},
		"학교에서 친구":                                      {found: []string{"친구", "학교에서 친", "\u1112\u1161\u11a8\u1100\u116d"}},
		"ไปเที่ยวทะเล":                                 {found: []string{"ทะเล", "เที่ยว"}, notFound: []string{"ทะล"}},
		"Party 🎂🎈":                                     {found: []string{"🎂", "party 🎂"}, notFound: []string{"🎁"}},
	}
	d := sitDown(t)
	ids := make(map[string]securestore.ID)
	for text := range tests {
		ids[text] = d.newEntry().write(text).save.Entry
	}
	// A file name and the description of an image are not part of the sentence around them.
	photo := d.attach("Lake-house_2024.jpg")
	text := fmt.Sprintf("Before ![red herons](attachments/%s.jpg) after", photo)
	entry := d.newEntry().write(text)
	entry.attachments([]securestore.ID{d.attach("IMG_2041.HEIC"), d.attach("re\u0301sume\u0301.pdf")}, nil)
	ids[text] = entry.save.Entry
	tests[text] = sought{
		found:    []string{"before after", "red heron", "lake-house_2024", "Lake-house_2024.jpg", "house 2024", "img", "2041", "résumé.pdf"},
		notFound: []string{"before red", "after lake", "jpg img", "ake", photo.String()},
	}

	d.keepIndex(t.Context())
	d.awaitIndex()
	for text, test := range tests {
		check := func(words string, kind func(string) string, want bool) {
			t.Helper()
			if found := d.found(kind(words)); slices.Contains(found, ids[text]) != want {
				t.Errorf("%q in %q: found: %v, want %v", words, text, !want, want)
			}
		}
		for _, words := range test.found {
			check(words, asPhrase, true)
		}
		for _, words := range test.inAnyForm {
			check(words, inAnyForm, true)
		}
		for _, words := range test.notFound {
			check(words, asPhrase, false)
		}
	}
}

// expectIndexed checks that each word is found in the entries of today that have it, and nowhere else.
func (d *desk) expectIndexed() {
	d.Helper()
	for _, word := range []string{"first", "second", "third", "new", "newest", "late", "older", "old", "trip"} {
		var begin, equal []securestore.ID
		for _, e := range must(d.Day(today, nil))(d.T).Reveal().Entries {
			if strings.HasPrefix(e.Text, word) {
				begin = append(begin, e.ID)
			}
			if e.Text == word {
				equal = append(equal, e.ID)
			}
		}
		d.expectFound(asPhrase(word), begin...)
		d.expectFound(inAnyForm(word), equal...)
	}
}

func TestIndexFollowsEveryChange(t *testing.T) {
	for name, change := range changes {
		for result, saved := range map[string]bool{"saved": true, "saved with an unknown result": true, "not saved with an unknown result": false} {
			t.Run(name+", "+result, func(t *testing.T) {
				d := sitDown(t)
				s := change.set(d)
				d.keepIndex(t.Context())
				d.expectIndexed()
				if result == "saved" {
					d.must(change.do(t.Context(), s))
				} else {
					letRead := failAtTheEnd(t, d.paths, saved)
					if err := change.do(t.Context(), s); !errors.Is(err, securestore.ErrUnsure) {
						t.Errorf("got %v", err)
					}
					letRead()
					_ = d.describe()
				}
				d.expectIndexed()
			})
		}
	}
}

// fill adds many entries at once.
func (d *desk) fill(entries int) {
	d.Helper()
	closeJournal(d.T, d.Journal)
	useStore(d.T, d.paths, func(store *securestore.Store) error {
		return store.Update(d.Context(), d.now, func(tx *securestore.Tx) error {
			for i := range entries {
				content := fmt.Sprintf(`{"kind":"entry","date":"2020-01-01","created":"2020-01-01T12:00:00Z","edited":"2020-01-01T12:00:00Z",`+
					`"dialect":"commonmark-0.31.2+strikethrough+tasklist","tags":[],"attachments":[],"text":"%s number%d"}`, strings.Repeat("herons on the lake ", 100), i)
				if err := tx.Put(securestore.NewID(), "2020-01-01", []byte(content)); err != nil {
					return err
				}
			}
			return nil
		})
	})
	d.open()
}

const manyEntries = 3000

func TestWritingWorksWhileTheIndexIsBuilt(t *testing.T) {
	d := sitDown(t)
	d.fill(manyEntries)
	stopped := d.keepIndex(t.Context())
	entry := d.newEntry().write("swans")
	entry.write("two")
	select {
	case <-d.Indexed():
		t.Error("the index was finished before anything was saved")
	default:
	}
	d.must(d.Delete(t.Context(), d.newEntry().write("three").save.Entry, d.time()))
	d.awaitIndex()
	for word, want := range map[string]int{"herons": manyEntries, "number2999": 1, "swans": 0, "two": 1, "three": 0} {
		if found := d.search(journal.Range{}, inAnyForm(word)).Total; found != want {
			t.Errorf("%q was found in %d entries, want %d", word, found, want)
		}
	}
	closeJournal(t, d.Journal)
	if err := stopped(); !errors.Is(err, securestore.ErrClosed) {
		t.Errorf("after closing: %v", err)
	}
}

func TestBuildingTheIndexCanBeStopped(t *testing.T) {
	d := sitDown(t)
	d.fill(manyEntries)
	for how, test := range map[string]struct {
		stop func(endContext func())
		want error
	}{
		"the context ends":      {func(endContext func()) { endContext() }, context.Canceled},
		"the journal is closed": {func(func()) { closeJournal(t, d.Journal) }, securestore.ErrClosed},
	} {
		ctx, endContext := context.WithCancel(t.Context())
		stopped := d.keepIndex(ctx)
		time.Sleep(10 * time.Millisecond) // building takes many times longer
		start := time.Now()
		test.stop(endContext)
		if err := stopped(); !errors.Is(err, test.want) {
			t.Errorf("%s: %v", how, err)
		}
		if took := time.Since(start); took > time.Second {
			t.Errorf("%s: it took %v to stop", how, took)
		}
		select {
		case <-d.Indexed():
			t.Errorf("%s: the index is ready although it was stopped", how)
		default:
		}
		endContext()
		d.lock()
	}
}

func TestFailingIndexIsBuiltAgainAndDoesNotStopASave(t *testing.T) {
	d := sitDown(t)
	d.newEntry().write("first")
	d.keepIndex(t.Context())
	d.awaitIndex()
	d.must(d.BreakIndex())
	d.newEntry().write("second")
	d.expectIndexed()
}
