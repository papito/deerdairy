package journal_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

func (d *desk) search(within journal.Range, text string) journal.ListPage {
	d.Helper()
	within.Text = securestore.Hide(text)
	return must(d.List(d.Context(), within, nil))(d.T).Reveal()
}

func (d *desk) found(text string) (ids []securestore.ID) {
	d.Helper()
	for _, e := range d.search(journal.Range{}, text).Entries {
		ids = append(ids, e.ID)
	}
	return ids
}

func (d *desk) expectFound(text string, want ...securestore.ID) {
	d.Helper()
	byID := func(a, b securestore.ID) int { return bytes.Compare(a[:], b[:]) }
	if found := d.found(text); !slices.Equal(slices.SortedFunc(slices.Values(found), byID), slices.SortedFunc(slices.Values(want), byID)) {
		d.Errorf("%q was found in %v, want %v", text, found, want)
	}
}

// show puts brackets around what is marked.
func show(text string, marks []journal.Mark) string {
	units := utf16.Encode([]rune(text))
	for _, mark := range slices.Backward(marks) {
		units = slices.Insert(units, mark.End, ']')
		units = slices.Insert(units, mark.Start, '[')
	}
	return string(utf16.Decode(units))
}

// result is the first line, the excerpt, the names of attachments and the number of other names, with a slash between them.
func result(e journal.ListedEntry) string {
	parts := []string{show(e.FirstLine, e.FirstLineMarks)}
	for _, marked := range append([]journal.Marked{e.Excerpt}, e.MatchingNames...) {
		if marked.Text != "" {
			parts = append(parts, show(marked.Text, marked.Marks))
		}
	}
	if e.OtherMatchingNames > 0 {
		parts = append(parts, fmt.Sprint("+", e.OtherMatchingNames))
	}
	return strings.Join(parts, " / ")
}

func TestSearch(t *testing.T) {
	d := sitDown(t)
	for _, e := range []struct {
		date        journal.Date
		text        string
		tags, files []string
	}{
		{"2026-12-21", "Fog", nil, []string{"IMG_1.heic", "IMG_2.heic", "IMG_3.heic", "IMG_4.heic", "Otter.heic", "Badger.heic"}},
		{"2026-12-20", "I was running by the lake", []string{"Work"}, nil},
		{"2026-12-19", "She runs. The lake-house was cold", []string{"Work", "Home"}, nil},
		{"2026-12-18", "The runner’s café in Zürich isn’t open", nil, nil},
		{"2026-12-17", "A **long** walk\n\n" + strings.Repeat("before ", 20) + "Two herons flew over the lake. " + strings.Repeat("after ", 50), nil, nil},
		{"2026-12-16", "C++ or C#, a*b, NEAR(x y) AND col:z, 5\" wide, 1.5 €", nil, nil},
		{"2026-12-15", "", []string{"Home"}, []string{"Heron-house_2024.jpg", "notes.txt"}},
		{"2026-12-14", "🎂🎈 Party", nil, nil},
		{"2026-12-13", "昨日は東京タワーに行った", nil, nil},
		{"2026-12-12", "我在北京用iPhone拍照", nil, nil},
		{"2026-12-11", "학교에서 친구 ﾀﾜｰ ทะเล", nil, nil},
	} {
		tab := d.newEntry()
		tab.save.Date = e.date
		tab.write(e.text)
		var files []securestore.ID
		for _, name := range e.files {
			files = append(files, d.attach(name))
		}
		tab.attachments(files, nil)
		tab.retag(e.tags...)
	}
	changed := d.newEntry().write("running in a past version").save.Entry
	d.edit(changed).write("changed")
	d.must(d.Delete(t.Context(), d.newEntry().write("running, but deleted").save.Entry, d.time()))
	d.keepIndex(t.Context())

	const (
		running, runs   = "I was [running] by the lake", "She [runs]. The lake-house was cold"
		symbols         = "C++ or C#, a*b, NEAR(x y) AND col:z, 5\" wide, 1.5 €"
		byLake, atHouse = "I was running by the [lake]", "She runs. The [lake]-house was cold"
	)
	// flew has 60 characters before the match, and 240 characters in all.
	flew := func(line, sentence string, before, after int) string {
		return line + " / …" + strings.Repeat("before ", before) + sentence + strings.Repeat(" after", after) + "…"
	}
	work, home := d.tag("Work"), d.tag("Home")
	for _, test := range []struct {
		search string
		within journal.Range
		want   []string // the newest first
	}{
		// The word being typed
		{search: "r", want: []string{running, runs, "The [runner]’s café in Zürich isn’t open"}},
		{search: "runn", want: []string{running, "The [runner]’s café in Zürich isn’t open"}},
		{search: "running", want: []string{running, runs}},
		{search: "running ", want: []string{running, runs}},
		{search: "runn ", want: []string{running, "The [runner]’s café in Zürich isn’t open"}},
		{search: "runn.", want: nil},
		{search: "unning", want: nil},

		// Several words
		{search: "run lake", want: []string{"I was [running] by the [lake]", "She [runs]. The [lake]-house was cold"}},
		{search: "LAKES Run", want: []string{"I was [running] by the [lake]", "She [runs]. The [lake]-house was cold"}},
		{search: "runn lake", want: nil},
		{search: "lake heron", want: []string{flew("A long walk", "Two [herons] flew over the [lake].", 8, 25)}},
		{search: "walk heron", want: []string{flew("A long [walk]", "Two [herons] flew over the lake.", 8, 25)}},
		{search: "heron", want: []string{flew("A long walk", "Two [herons] flew over the lake.", 8, 25), " / [Heron]-house_2024.jpg"}},

		// Accents, capitals and width
		{search: "CAFE zuri", want: []string{"The runner’s [café] in [Zürich] isn’t open"}},
		{search: "cafe\u0301 Ｚürich", want: []string{"The runner’s [café] in [Zürich] isn’t open"}},

		// Phrases
		{search: `"by the lake"`, want: []string{"I was running [by the lake]"}},
		{search: `"by the la`, want: []string{"I was running [by the lake]"}},
		{search: `"by the la"`, want: nil},
		{search: `"lake the"`, want: nil},
		{search: `"run"`, want: nil},
		{search: `„the lake“ «WAS»`, want: []string{"I [was] running by [the lake]", "She runs. [The lake]-house [was] cold"}},
		{search: `“the lake” run`, want: []string{"I was [running] by [the lake]", "She [runs]. [The lake]-house was cold"}},
		{search: `「東京タワー」`, want: []string{"昨日は[東京タワー]に行った"}},
		{search: `"walk we"`, want: nil}, // they are in different paragraphs

		// Punctuation
		{search: "isn't", want: []string{"The runner’s café in Zürich [isn’t] open"}},
		{search: "c++", want: []string{"[C]++ or [C]#, a*b, NEAR(x y) AND col:z, 5\" wide, 1.5 €"}},
		{search: "a*b", want: []string{"C++ or C#, [a*b], NEAR(x y) AND col:z, 5\" wide, 1.5 €"}},
		{search: "NEAR(x y)", want: []string{"C++ or C#, a*b, [NEAR(x] [y]) AND col:z, 5\" wide, 1.5 €"}},
		{search: "AND col:z ^wide", want: []string{"C++ or C#, a*b, NEAR(x y) [AND] [col:z], 5\" [wide], 1.5 €"}},
		{search: `1.5 "`, want: []string{"C++ or C#, a*b, NEAR(x y) AND col:z, 5\" wide, [1.5] €"}},
		{search: "½", want: nil}, // these are the words 1 and 2
		{search: "lake OR herons", want: nil},
		{search: "text:lake", want: nil},
		{search: "lake\x00\x1b!", want: []string{byLake, atHouse, flew("A long walk", "Two herons flew over the [lake].", 5, 29)}},
		{search: "lake \xff\xfe", want: nil},
		{search: strings.Repeat("by lake ", 10_000), want: []string{"I was running [by] the [lake]"}},
		{search: strings.Repeat("x", 100_000), want: nil},
		{search: "🎈", want: []string{"🎂[🎈] Party"}},
		{search: "🎂 party", want: []string{"[🎂]🎈 [Party]"}},

		// Attachments
		{search: "house 2024.j", want: []string{" / Heron-[house]_[2024.jpg]"}},
		{search: "txt", want: []string{" / notes.[txt]"}},
		{search: `"jpg notes"`, want: nil},
		{search: "im", want: []string{"Fog / [IMG]_1.heic / [IMG]_2.heic / [IMG]_3.heic / +1"}},
		{search: "heic badger otter fog", want: []string{"[Fog] / IMG_1.[heic] / [Otter].[heic] / [Badger].[heic] / +3"}},

		// Scripts without spaces between words
		{search: "京", want: []string{"昨日は東[京]タワーに行った", "我在北[京]用iPhone拍照"}},
		{search: `"京" 北`, want: []string{"我在[北京]用iPhone拍照"}},
		{search: "東「京」", want: []string{"昨日は[東京]タワーに行った"}},
		{search: "東京", want: []string{"昨日は[東京]タワーに行った"}},
		{search: "東京タ", want: []string{"昨日は[東京タ]ワーに行った"}},
		{search: "東タ", want: nil},
		{search: "行った 東京", want: []string{"昨日は[東京]タワーに[行った]"}},
		{search: "った", want: []string{"昨日は東京タワーに行[った]"}},
		{search: "タワー", want: []string{"昨日は東京[タワー]に行った", "학교에서 친구 [ﾀﾜｰ] ทะเล"}},
		{search: "用iph", want: []string{"我在北京[用iPhone]拍照"}},
		{search: "照", want: []string{"我在北京用iPhone拍[照]"}},
		{search: "학교", want: []string{"[학교]에서 친구 ﾀﾜｰ ทะเล"}},
		{search: "ทะเ", want: []string{"학교에서 친구 ﾀﾜｰ [ทะเ]ล"}},

		// With filters
		{search: "lake", within: journal.Range{Tags: ids(work)}, want: []string{byLake, atHouse}},
		{search: "lake", within: journal.Range{Tags: ids(work, home)}, want: []string{atHouse}},
		{search: "lake", within: journal.Range{From: "2026-12-20"}, want: []string{byLake}},
		{search: "lake", within: journal.Range{To: "2026-12-19", Tags: ids(work)}, want: []string{atHouse}},
		{search: "heron", within: journal.Range{Tags: ids(work)}, want: nil},
	} {
		found := d.search(test.within, test.search)
		var got []string
		days := make(map[journal.Date]bool)
		for _, e := range found.Entries {
			got = append(got, result(e))
			days[e.Date] = true
		}
		name := test.search[:min(len(test.search), 50)]
		if d.expect(name, got, test.want...); found.Total != len(test.want) || found.Days != len(days) || found.Next != nil {
			t.Errorf("%q: %d entries on %d days, next %v", name, found.Total, found.Days, found.Next)
		}
	}
	for _, nothing := range []string{"", " \t\n", `"`, `""`, "„“", "*", "?!", "\x00", "\u00ad"} {
		found := d.search(journal.Range{To: "2026-12-16"}, nothing)
		if found.Total != 6 || result(found.Entries[0]) != symbols {
			t.Errorf("%q does not find everything: %d entries", nothing, found.Total)
		}
	}
}

// Whatever is written and searched for, there is no error, and each result has something marked.
func TestResultsShowWhyTheyWereFound(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	pieces := []string{"run", "running", "runs", "runner", "ran", "fly", "flies", "flying", "sky", "skies", "eyes", "eye", "one", "on", "die", "dying", "a", "s", "is",
		"Café", "Ærø", "ｗｉｄｅ", "½", "ﬁre", "soft\u00adly", "東京", "京", "タワー", "か\u3099", "㍿", "학교", "ㄱ", "ทะเล", "🎂", "👩\u200d👧", "❤\ufe0f",
		" ", " ", " ", " ", " ", "\n\n", "\n", "-", ".", "'", "’", "*", "_", "\"", "„", "“", "「", "」", "(", ")", "&amp;", "[a](https://example.com)", "`", "<b>", "\x00", "\xff"}
	some := func(most int) string {
		var text strings.Builder
		for range 1 + random.IntN(most) {
			text.WriteString(pieces[random.IntN(len(pieces))])
		}
		return text.String()
	}
	d := sitDown(t)
	for range 60 {
		d.newEntry().write(strings.ToValidUTF8(some(150), "")).attachments(ids(d.attach("a"+strings.ToValidUTF8(some(5), ""))), nil)
	}
	d.keepIndex(t.Context())
	everything := d.search(journal.Range{}, "").Total
	results := 0
	for range 500 {
		text := some(6)
		found := d.search(journal.Range{}, text)
		for _, e := range found.Entries {
			marks := len(e.FirstLineMarks) + len(e.Excerpt.Marks) + len(e.MatchingNames)
			if found.Total < everything && marks == 0 {
				t.Errorf("%q was found in %q, but nothing is marked", text, d.entry(e.ID).Text)
			}
			results += marks
		}
	}
	if results == 0 {
		t.Error("nothing was found")
	}
}

func TestSearchFindsEntriesAsTheyAreNow(t *testing.T) {
	d := sitDown(t)
	d.keepIndex(t.Context())
	tab := d.newEntry()
	for range 20 {
		for _, step := range []struct {
			what string
			do   func()
			want string
		}{
			{"writing", func() { tab.write("a lake") }, "a [lake]"},
			{"changing", func() { tab.write("a swan") }, ""},
			{"adding a file", func() { tab.attachments(ids(d.attach("lake.txt")), nil) }, "a swan / [lake].txt"},
			{"deleting", func() { d.must(d.Delete(t.Context(), tab.save.Entry, d.time())) }, ""},
			{"restoring", func() { d.must(d.Restore(t.Context(), tab.save.Entry, d.time())) }, "a swan / [lake].txt"},
			{"starting another entry", func() {
				d.must(d.Delete(t.Context(), tab.save.Entry, d.time()))
				tab = d.newEntry()
			}, ""},
		} {
			step.do()
			var got string
			for _, e := range d.search(journal.Range{}, "lake").Entries {
				got += result(e)
			}
			if got != step.want {
				t.Fatalf("after %s: %q, want %q", step.what, got, step.want)
			}
		}
	}
}

func TestSearchThatCannotBeAnswered(t *testing.T) {
	d := sitDown(t)
	d.fill(manyEntries)
	herons := journal.Range{Text: securestore.Hide("herons")}
	if _, err := d.List(t.Context(), herons, nil); !errors.Is(err, journal.ErrNotSearchable) {
		t.Errorf("without an index: %v", err)
	}
	if found := d.search(journal.Range{To: "2020-01-01"}, "?"); found.Total != manyEntries {
		t.Errorf("without an index, a list has %d entries", found.Total)
	}
	stopped := d.keepIndex(t.Context())
	d.awaitIndex()

	// The writer types on, so the page gives up most searches.
	random := rand.New(rand.NewPCG(1, 2))
	gaveUp := 0
	for range 200 {
		ctx, giveUp := context.WithTimeout(t.Context(), time.Duration(random.IntN(2000))*time.Microsecond)
		if _, err := d.List(ctx, herons, nil); errors.Is(err, context.DeadlineExceeded) {
			gaveUp++
		} else if err != nil {
			t.Fatal(err)
		}
		giveUp()
	}
	if gaveUp == 0 {
		t.Error("no search was given up")
	}
	d.newEntry().write("more herons")
	if found := d.search(journal.Range{}, "herons"); found.Total != manyEntries+1 {
		t.Errorf("after searches that were given up, %d entries were found", found.Total)
	}

	closeJournal(t, d.Journal)
	if err := stopped(); !errors.Is(err, securestore.ErrClosed) {
		t.Error(err)
	}
	if _, err := d.List(t.Context(), herons, nil); !errors.Is(err, securestore.ErrClosed) {
		t.Errorf("after closing: %v", err)
	}
}
