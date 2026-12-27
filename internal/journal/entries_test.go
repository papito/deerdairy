package journal_test

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

const today journal.Date = "2026-12-25"

// desk is a writer with one open journal and a clock.
type desk struct {
	*testing.T
	*journal.Journal
	paths securestore.Paths
	now   time.Time
	zone  int // minutes ahead of UTC
}

func sitDown(t *testing.T) *desk { return sitDownAt(t, newJournal(t)) }

func sitDownAt(t *testing.T, paths securestore.Paths) *desk {
	d := &desk{T: t, paths: paths, now: now}
	d.open()
	t.Cleanup(func() { _ = d.Close() })
	return d
}

func (d *desk) open() {
	d.Helper()
	j, err := journal.Open(d.Context(), d.paths, recoveryKey, d.now)
	if err != nil {
		d.Fatal(err)
	}
	d.Journal = j
}

func (d *desk) lock() {
	d.Helper()
	closeJournal(d.T, d.Journal)
	d.open()
}

// time lets a minute pass, so that no two actions happen at the same time.
func (d *desk) time() time.Time {
	d.Helper()
	d.now = d.now.Add(time.Minute)
	return must(journal.LocalTime(d.now, d.zone))(d.T)
}

func must[T any](value T, err error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
}

func (d *desk) must(err error) {
	d.Helper()
	if err != nil {
		d.Fatal(err)
	}
}

// tab is a page with one editing session.
type tab struct {
	desk *desk
	save journal.Save
}

func (d *desk) newEntry() *tab {
	return &tab{d, journal.Save{Entry: securestore.NewID(), Session: securestore.NewID(), Date: today}}
}

func (d *desk) edit(id securestore.ID) *tab {
	d.Helper()
	e := d.entry(id)
	return &tab{d, journal.Save{Entry: id, Session: securestore.NewID(), Base: e.Revision, Date: e.Date}}
}

func (d *desk) entry(id securestore.ID) journal.Entry {
	d.Helper()
	return must(d.Entry(id))(d.T).Reveal()
}

func hide(text string) securestore.Hidden[*string] { return securestore.Hide(&text) }

func (tab *tab) try(text string) (journal.Saved, error) {
	tab.save.Number++
	tab.save.Text = hide(text)
	return tab.send()
}

func (tab *tab) send() (journal.Saved, error) {
	saved, err := tab.desk.Save(tab.desk.Context(), tab.save, tab.desk.time())
	if err == nil && !saved.OutOfDate {
		tab.save.Base = saved.Revision
	}
	return saved, err
}

func (tab *tab) write(text string) *tab {
	tab.desk.Helper()
	if saved, err := tab.try(text); err != nil || saved.OutOfDate {
		tab.desk.Fatalf("writing %q: %+v, %v", text, saved, err)
	}
	return tab
}

// writeTooLate returns where the text was kept.
func (tab *tab) writeTooLate(text string) journal.KeptAt {
	tab.desk.Helper()
	saved, err := tab.try(text)
	if err != nil || !saved.OutOfDate || saved.Revision != 0 {
		tab.desk.Fatalf("writing %q: %+v, %v", text, saved, err)
	}
	return saved.Kept
}

func (tab *tab) move(day journal.Date) {
	tab.desk.Helper()
	tab.save.Number++
	tab.save.Text = securestore.Hidden[*string]{}
	tab.save.Date = day
	if saved, err := tab.send(); err != nil || saved.OutOfDate {
		tab.desk.Fatalf("%+v, %v", saved, err)
	}
}

func (d *desk) texts(day journal.Date) (found []string) {
	d.Helper()
	for _, e := range must(d.Day(day, nil))(d.T).Reveal().Entries {
		found = append(found, e.Text)
	}
	return found
}

func (d *desk) pastTexts(id securestore.ID) (found []string) {
	d.Helper()
	for _, p := range must(d.PastVersions(id))(d.T).Reveal() {
		found = append(found, must(d.PastVersion(p.ID))(d.T).Reveal().Text)
	}
	return found
}

func (d *desk) deleted() (found []string) {
	d.Helper()
	for _, e := range must(d.RecentlyDeleted(nil))(d.T).Reveal().Entries {
		found = append(found, string(e.Date)+" "+e.FirstLine)
	}
	return found
}

func (d *desk) expect(what string, got []string, want ...string) {
	d.Helper()
	if !slices.Equal(got, want) {
		d.Errorf("%s: %q, want %q", what, got, want)
	}
}

func (d *desk) expectToday(want ...string) {
	d.Helper()
	d.expect("today", d.texts(today), want...)
}

func TestTextComesBackByteForByte(t *testing.T) {
	d := sitDown(t)
	texts := map[string]string{
		"line ends":                 "one\r\ntwo\rthree\nfour\n\n",
		"tabs and spaces":           "\t  at the start, and at the end \t \n ",
		"NUL":                       "before\x00after",
		"a byte order mark":         "\ufeffat the start",
		"emoji":                     "👩‍👩‍👧 🦌 🏴\U000e0067\U000e0062\U000e0065\U000e006e\U000e0067\U000e007f",
		"combining and precomposed": "e\u0301 \u00e9 \u1ed9 o\u0323\u0302",
		"invisible characters":      "\u200b\u2028\u2029\u00ad\u202e",
		"no character":              "\uffff\ufdd0",
		"Markdown and HTML":         "| a | b |\n|---|---|\n\n<script>alert(\"&amp;\")</script>\\",
		"long":                      strings.Repeat("a long text ", 100_000),
	}
	ids := make(map[string]securestore.ID)
	for name, text := range texts {
		tab := d.newEntry().write("something else")
		ids[name] = tab.write(text).save.Entry
	}
	for range 2 {
		for name, id := range ids {
			if got := d.entry(id).Text; got != texts[name] {
				t.Errorf("%s: got %.100q", name, got)
			}
		}
		d.lock()
	}
}

func TestEntriesOfADayKeepTheOrderInWhichTheyWereCreated(t *testing.T) {
	d := sitDown(t)
	d.zone = 10 * 60
	first := d.newEntry().write("first")
	d.zone = -8 * 60 // the local time is earlier
	d.newEntry().write("second")
	d.zone = 0
	third := d.newEntry().write("third")
	other := d.newEntry().write("moved here")
	other.move("2026-12-26")
	third.move("2026-12-26")
	first.write("first, changed")

	var atTheSameTime []string
	for range 10 {
		tab := d.newEntry()
		d.now = now
		tab.save.Date = "2026-01-01"
		tab.write(tab.save.Entry.String())
		atTheSameTime = append(atTheSameTime, tab.save.Entry.String())
	}
	slices.Sort(atTheSameTime)
	for range 2 {
		d.expectToday("first, changed", "second")
		d.expect("the next day", d.texts("2026-12-26"), "third", "moved here")
		d.expect("a day without entries", d.texts("2026-12-27"))
		d.expect("at the same time", d.texts("2026-01-01"), atTheSameTime...)
		d.lock()
	}
}

func TestEntriesStayOnTheirDay(t *testing.T) {
	local := time.Local
	t.Cleanup(func() { time.Local = local })
	d := sitDown(t)
	ids := make(map[string]securestore.ID)
	for name, test := range map[string]struct {
		utc         string
		zone        int
		day         journal.Date
		wantCreated string
		wantOther   bool
	}{
		"before midnight":          {"2026-12-25T04:59:59Z", -5 * 60, "2026-12-24", "2026-12-24T23:59:59-05:00", false},
		"at midnight":              {"2026-12-25T05:00:00Z", -5 * 60, "2026-12-25", "2026-12-25T00:00:00-05:00", false},
		"begun before midnight":    {"2026-12-25T05:00:30Z", -5 * 60, "2026-12-24", "2026-12-25T00:00:30-05:00", true},
		"far in the east":          {"2026-12-24T10:00:00Z", 14 * 60, "2026-12-25", "2026-12-25T00:00:00+14:00", false},
		"in a half-hour time zone": {"2026-12-24T18:29:59Z", 5*60 + 30, "2026-12-24", "2026-12-24T23:59:59+05:30", false},
		"about last year":          {"2026-01-01T12:00:00Z", 0, "2025-12-31", "2026-01-01T12:00:00Z", true},
		"about the future":         {"2026-01-01T12:00:00Z", 0, "9999-12-31", "2026-01-01T12:00:00Z", true},
		"before clocks go forward": {"2027-03-28T00:59:59Z", 60, "2027-03-28", "2027-03-28T01:59:59+01:00", false},
		"after clocks go forward":  {"2027-03-28T01:00:00Z", 120, "2027-03-28", "2027-03-28T03:00:00+02:00", false},
		"last hour of a short day": {"2027-03-28T21:59:59Z", 120, "2027-03-28", "2027-03-28T23:59:59+02:00", false},
		"before clocks go back":    {"2027-10-31T00:30:00Z", 120, "2027-10-31", "2027-10-31T02:30:00+02:00", false},
		"after clocks go back":     {"2027-10-31T01:30:00Z", 60, "2027-10-31", "2027-10-31T02:30:00+01:00", false},
		"last hour of a long day":  {"2027-10-31T22:59:59Z", 60, "2027-10-31", "2027-10-31T23:59:59+01:00", false},
		"on 29 February":           {"2028-02-29T12:00:00Z", 0, "2028-02-29", "2028-02-29T12:00:00Z", false},
	} {
		created := must(time.Parse(time.RFC3339, test.utc))(t)
		tab := d.newEntry()
		tab.save.Date, tab.save.Number, tab.save.Text = test.day, 1, hide(name)
		must(d.Save(t.Context(), tab.save, must(journal.LocalTime(created, test.zone))(t)))(t)
		ids[name] = tab.save.Entry
		for _, zone := range []string{"UTC", "America/New_York", "Asia/Tokyo", "Pacific/Kiritimati"} {
			time.Local = must(time.LoadLocation(zone))(t)
			d.lock()
			e := d.entry(ids[name])
			if got := e.Created.Format(time.RFC3339); got != test.wantCreated || string(e.Date) != string(test.day) || e.WrittenOnAnotherDay != test.wantOther {
				t.Errorf("%s: created %s for %s, on another day: %v", name, got, string(e.Date), e.WrittenOnAnotherDay)
			}
			if !slices.Contains(d.texts(test.day), name) {
				t.Errorf("%s: the entry is not on its day", name)
			}
		}
	}
	for _, minutes := range []int{-12*60 - 1, 14*60 + 1} {
		if _, err := journal.LocalTime(now, minutes); !errors.Is(err, journal.ErrInvalidSave) {
			t.Errorf("a time zone %d minutes ahead: %v", minutes, err)
		}
	}
}

func TestSavesThatMakeNoSenseAreRefused(t *testing.T) {
	d := sitDown(t)
	valid := journal.Save{Entry: securestore.NewID(), Session: securestore.NewID(), Number: 1, Date: today, Text: hide("text")}
	for name, spoil := range map[string]func(*journal.Save){
		"no entry":         func(s *journal.Save) { s.Entry = securestore.ID{} },
		"no session":       func(s *journal.Save) { s.Session = securestore.ID{} },
		"no number":        func(s *journal.Save) { s.Number = 0 },
		"no date":          func(s *journal.Save) { s.Date = "" },
		"no such date":     func(s *journal.Save) { s.Date = "2026-02-29" },
		"not a date":       func(s *journal.Save) { s.Date = "25 December" },
		"half of a letter": func(s *journal.Save) { s.Text = hide("\xc3") },
	} {
		save := valid
		spoil(&save)
		if _, err := d.Save(t.Context(), save, now); !errors.Is(err, journal.ErrInvalidSave) {
			t.Errorf("%s: %v", name, err)
		}
	}
	d.expectToday()
	must(d.Save(t.Context(), valid, now))(t)
	d.expectToday("text")
}

func TestSaveCanBeReadFromJSON(t *testing.T) {
	const ids = `"entry":"0123456789abcdef0123456789abcdef","session":"fedcba9876543210fedcba9876543210"`
	var save journal.Save
	if err := json.Unmarshal([]byte(`{`+ids+`,"number":2,"base":9007199254740991,"text":"","date":"2026-12-24"}`), &save); err != nil {
		t.Fatal(err)
	}
	if text := save.Text.Reveal(); text == nil || *text != "" || save.Base != 1<<53-1 || string(save.Date) != "2026-12-24" {
		t.Errorf("got %+v", save)
	}
	for _, date := range []string{"", "2026-2-3", "2026-02-30", "2026-12-24T00:00:00Z"} {
		if err := json.Unmarshal([]byte(`{"date":"`+date+`"}`), &save); err == nil {
			t.Errorf("accepted the date %q", date)
		}
	}
}

func TestOneSessionMakesOnePastVersion(t *testing.T) {
	d := sitDown(t)
	id := d.newEntry().write("one").write("two").save.Entry
	d.expect("after creating", d.pastTexts(id))

	d.edit(id).write("two").move(today)
	d.expect("after a session without changes", d.pastTexts(id))
	d.edit(id).move("2026-12-24")
	d.expect("after a change of the date", d.pastTexts(id))
	if got := d.entry(id); got.Text != "two" || string(got.Date) != "2026-12-24" {
		t.Errorf("the text is %q on %s", got.Text, string(got.Date))
	}

	d.edit(id).write("three").write("four").write("two").write("five")
	d.expect("after many saves", d.pastTexts(id), "two")
	last := d.edit(id).write("six")
	d.lock()
	d.expect("after another session", d.pastTexts(id), "five", "two")
	last.save.Session, last.save.Number = securestore.NewID(), 0
	last.write("seven")
	d.expect("after locking", d.pastTexts(id), "six", "five", "two")
}

func TestTimesOfAnEntryAndItsPastVersions(t *testing.T) {
	d := sitDown(t)
	d.zone = -5 * 60
	tab := d.newEntry().write("one")
	created := d.now
	d.edit(tab.save.Entry).write("one")
	if e := d.entry(tab.save.Entry); !e.Created.Equal(created) || !e.Edited.Equal(created) {
		t.Errorf("created %v, edited %v, want both at %v", e.Created, e.Edited, created)
	}
	d.edit(tab.save.Entry).write("two").write("three")
	if e := d.entry(tab.save.Entry); !e.Created.Equal(created) || !e.Edited.Equal(d.now) || !d.LastChange().Equal(d.now) {
		t.Errorf("created %v, edited %v, last change %v, want %v and %v", e.Created, e.Edited, d.LastChange(), created, d.now)
	}
	past := must(d.PastVersions(tab.save.Entry))(t).Reveal()
	if len(past) != 1 || !past[0].Edited.Equal(created) || !past[0].Kept.Equal(created.Add(2*time.Minute)) {
		t.Errorf("past versions %+v", past)
	}
	edited := d.now
	d.edit(tab.save.Entry).write("four").write("")
	if e := d.entry(tab.save.Entry); !e.Edited.Equal(edited) || !e.Deleted.Equal(d.now) {
		t.Errorf("edited %v, deleted %v, want %v and %v", e.Edited, e.Deleted, edited, d.now)
	}
}

func TestEmptyEntryIsNeverSaved(t *testing.T) {
	d := sitDown(t)
	tab := d.newEntry()
	for _, nothing := range []string{"", " \r\n\t\u00a0"} {
		if tab.write(nothing); tab.save.Base != 0 {
			t.Errorf("%q was saved", nothing)
		}
	}
	d.expectToday()
	tab.write("something")
	created := d.now
	tab.write(" ")
	d.expectToday()
	d.expect("Recently deleted", d.deleted())
	tab.save.Date = "2026-12-24"
	tab.write("something else")
	if e := d.entry(tab.save.Entry); !e.Created.Equal(created) || e.Text != "something else" || string(e.Date) != "2026-12-24" {
		t.Errorf("got %q, created %v, want the time from before: %v", e.Text, e.Created, created)
	}
	d.expect("past versions", d.pastTexts(tab.save.Entry))
	useStoreAfter(d, func(records map[string]int) {
		if len(records) != 1 {
			t.Errorf("records: %v", records)
		}
	})
}

// useStoreAfter counts the records by their description.
func useStoreAfter(d *desk, check func(records map[string]int)) {
	d.Helper()
	closeJournal(d.T, d.Journal)
	records := make(map[string]int)
	useStore(d.T, d.paths, func(store *securestore.Store) error {
		for record, err := range store.Records() {
			if err != nil {
				return err
			}
			records[record.Description()]++
		}
		return nil
	})
	check(records)
	d.open()
}

// changeRecord changes the JSON of a record without the journal package.
func (d *desk) changeRecord(id securestore.ID, old, new string) {
	d.Helper()
	closeJournal(d.T, d.Journal)
	useStore(d.T, d.paths, func(store *securestore.Store) error {
		record, err := store.Record(id)
		if err != nil {
			return err
		}
		content := strings.Replace(string(record.Content()), old, new, 1)
		return store.Update(d.Context(), d.now, func(tx *securestore.Tx) error { return tx.Put(id, record.Description(), []byte(content)) })
	})
	d.open()
}

func TestEmptiedEntryGoesToRecentlyDeletedAsItWasBeforeTheSession(t *testing.T) {
	for name, edit := range map[string]func(*tab){
		"at once":                   func(*tab) {},
		"after other changes":       func(tab *tab) { tab.write("changed").write("changed again") },
		"after a change of date":    func(tab *tab) { tab.move("2026-12-30") },
		"after both":                func(tab *tab) { tab.write("changed").move("2026-12-30") },
		"after being emptied":       func(tab *tab) { tab.write("changed").write("").write("changed again") },
		"after the same text again": func(tab *tab) { tab.write("").write("before") },
	} {
		t.Run(name, func(t *testing.T) {
			d := sitDown(t)
			id := d.newEntry().write("long ago").save.Entry
			d.edit(id).write("before")
			tab := d.edit(id)
			edit(tab)
			day := tab.save.Date
			tab.write("\n")
			d.expect("the day", d.texts(day))
			d.expect("Recently deleted", d.deleted(), string(today)+" before")
			d.expect("past versions", d.pastTexts(id), "long ago")

			tab.write("back")
			d.expect("the day", d.texts(day), "back")
			d.expect("Recently deleted", d.deleted())
			d.expect("past versions", d.pastTexts(id), "before", "long ago")
			tab.write("back again")
			d.expect("past versions", d.pastTexts(id), "before", "long ago")

			tab.write("")
			d.must(d.Restore(t.Context(), id, d.time()))
			d.lock()
			d.expectToday("before")
			d.expect("past versions", d.pastTexts(id), "long ago")
		})
	}
}

func TestEmptyingAfterThePastVersionWasCleared(t *testing.T) {
	d := sitDown(t)
	id := d.newEntry().write("before").save.Entry
	tab := d.edit(id).write("changed")
	d.must(d.ClearPastVersions(t.Context(), id, d.time()))
	d.expect("past versions", d.pastTexts(id))
	tab.write("changed again")
	d.expect("past versions", d.pastTexts(id))
	tab.write("")
	d.expect("Recently deleted", d.deleted(), string(today)+" changed again")
}

func TestSavesCanBeRepeatedAndOvertakeEachOther(t *testing.T) {
	d := sitDown(t)
	id := d.newEntry().write("before").save.Entry
	tab := d.edit(id)
	first, second, third := tab.save, tab.save, tab.save
	first.Number, first.Text = 1, hide("one")
	second.Number, second.Text = 2, hide("one two")
	third.Number, third.Text = 3, hide("one two three")

	send := func(save journal.Save) journal.Saved {
		t.Helper()
		return must(d.Save(t.Context(), save, d.time()))(t)
	}
	// The answer to the first save is lost, so the page still has the old base.
	send(first)
	answer := send(third)
	revision := d.entry(id).Revision
	for _, save := range []journal.Save{second, first, third, third} {
		if got := send(save); !reflect.DeepEqual(got, answer) {
			t.Errorf("got %+v, want %+v", got, answer)
		}
	}
	if e := d.entry(id); e.Text != "one two three" || e.Revision != revision || answer.Revision != revision {
		t.Errorf("the text is %q", e.Text)
	}
	d.expect("past versions", d.pastTexts(id), "before")

	// Even if the entry was changed elsewhere, a repeated save gets the same answer as before, and not the new revision.
	d.edit(id).write("elsewhere")
	if got := send(third); !reflect.DeepEqual(got, answer) {
		t.Errorf("got %+v, want %+v", got, answer)
	}
	tab.save.Number, tab.save.Base = 3, answer.Revision
	tab.writeTooLate("one two three four")
	if got := d.entry(id).Text; got != "elsewhere" {
		t.Errorf("the text is %q", got)
	}
}

func TestNewEntryWhoseFirstAnswerIsLost(t *testing.T) {
	d := sitDown(t)
	tab := d.newEntry().write("one")
	tab.save.Base = 0
	tab.write("one two")
	tab.save.Base = 0
	tab.write("")
	tab.save.Base = 12345 // the answer to the save that emptied it is lost
	tab.write("three")
	d.expectToday("three")
	d.expect("past versions", d.pastTexts(tab.save.Entry))
}

func TestTextFromAnOutOfDateTabIsKept(t *testing.T) {
	type state struct {
		today, past, deleted []string
	}
	for name, test := range map[string]struct {
		meanwhile func(d *desk, id securestore.ID)
		want      state
	}{
		"the entry was changed": {
			func(d *desk, id securestore.ID) { d.edit(id).write("newer") },
			state{[]string{"newer"}, []string{"mine, continued", "original"}, nil},
		},
		"only its date was changed": {
			func(d *desk, id securestore.ID) { d.edit(id).move("2026-12-24"); d.edit(id).move(today) },
			state{[]string{"original"}, []string{"mine, continued"}, nil},
		},
		"it was deleted": {
			func(d *desk, id securestore.ID) { d.must(d.Delete(d.Context(), id, d.time())) },
			state{[]string{"mine, continued"}, nil, []string{"2026-12-25 original"}},
		},
		"it was emptied": {
			func(d *desk, id securestore.ID) { d.edit(id).write("newer").write("") },
			state{[]string{"mine, continued"}, nil, []string{"2026-12-25 original"}},
		},
		"it was deleted and restored": {
			func(d *desk, id securestore.ID) {
				d.must(errors.Join(d.Delete(d.Context(), id, d.time()), d.Restore(d.Context(), id, d.time())))
			},
			state{[]string{"original"}, []string{"mine, continued"}, nil},
		},
		"it was deleted for good": {
			func(d *desk, id securestore.ID) {
				d.must(errors.Join(d.Delete(d.Context(), id, d.time()), d.DeleteForGood(d.Context(), id, d.time())))
			},
			state{[]string{"mine, continued"}, nil, nil},
		},
	} {
		for _, wroteBefore := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, the late tab saved before: %v", name, wroteBefore), func(t *testing.T) {
				d := sitDown(t)
				late := d.newEntry().write("original")
				id := late.save.Entry
				if !wroteBefore {
					late = d.edit(id)
				}
				test.meanwhile(d, id)
				kept := late.writeTooLate("mine")
				if again := late.writeTooLate("mine, continued"); again != kept {
					t.Errorf("kept at %+v, then at %+v", kept, again)
				}
				late.save.Text = securestore.Hidden[*string]{}
				late.save.Number++
				if saved := must(late.send())(t); !saved.OutOfDate || saved.Kept != kept {
					t.Errorf("a save without text: %+v", saved)
				}
				if again := late.writeTooLate(""); again != kept {
					t.Errorf("an empty text: %+v", again)
				}
				for range 2 {
					d.expectToday(test.want.today...)
					d.expect("past versions", d.pastTexts(id), test.want.past...)
					d.expect("Recently deleted", d.deleted(), test.want.deleted...)
					if got := must(d.NotYetTold())(t); !slices.Equal(got, []journal.KeptAt{kept}) {
						t.Errorf("not told yet: %+v, want %+v", got, kept)
					}
					d.lock()
				}
				changed := d.LastChange()
				d.must(d.MarkTold(t.Context(), []journal.KeptAt{kept, {Entry: id}, {Entry: id, PastVersion: securestore.NewID()}}))
				d.lock()
				if got := must(d.NotYetTold())(t); got != nil || !d.LastChange().Equal(changed) {
					t.Errorf("not told yet: %+v, last change %v, want %v", got, d.LastChange(), changed)
				}
				d.expectToday(test.want.today...)
				d.expect("past versions", d.pastTexts(id), test.want.past...)
				for _, p := range must(d.PastVersions(id))(t).Reveal() {
					text := must(d.PastVersion(p.ID))(t).Reveal().Text
					if fromLateTab := strings.HasPrefix(text, "mine"); p.FromOutdatedTab != fromLateTab {
						t.Errorf("%q is from an outdated tab: %v", text, p.FromOutdatedTab)
					}
				}
			})
		}
	}
}

func TestOutOfDateSaveWithoutTextKeepsNothing(t *testing.T) {
	d := sitDown(t)
	id := d.newEntry().write("original").save.Entry
	late := d.edit(id)
	d.edit(id).write("newer")
	if kept := late.writeTooLate(" \n"); kept != (journal.KeptAt{}) {
		t.Errorf("kept at %+v", kept)
	}
	late.save.Date, late.save.Text = "2026-12-01", securestore.Hidden[*string]{}
	late.save.Number++
	if saved := must(late.send())(t); !reflect.DeepEqual(saved, journal.Saved{OutOfDate: true}) {
		t.Errorf("got %+v", saved)
	}
	d.expectToday("newer")
	d.expect("past versions", d.pastTexts(id), "original")
}

func TestKeptTextMovesWhenItsEntryIsDeleted(t *testing.T) {
	d := sitDown(t)
	id := d.newEntry().write("original").save.Entry
	late := d.edit(id)
	d.edit(id).write("newer")
	late.writeTooLate("mine")
	d.must(d.Delete(t.Context(), id, d.time()))
	kept := late.writeTooLate("mine, continued")
	created := d.now
	d.expectToday("mine, continued")
	d.expect("past versions", d.pastTexts(id), "original")
	d.must(d.Restore(t.Context(), id, d.time()))
	if again := late.writeTooLate("mine, continued again"); again != kept {
		t.Errorf("kept at %+v, then at %+v", kept, again)
	}
	d.expectToday("newer", "mine, continued again")
	if e := d.entry(kept.Entry); !e.Created.Equal(created) {
		t.Errorf("created %v, want %v", e.Created, created)
	}
}

func TestKeptEntryThatTheWriterHasChangedIsNotOverwritten(t *testing.T) {
	for name, change := range map[string]func(d *desk, id securestore.ID){
		"edited": func(d *desk, id securestore.ID) { d.edit(id).write("mine, edited") },
		"deleted": func(d *desk, id securestore.ID) {
			d.edit(id).write("mine, edited")
			d.must(d.Delete(d.Context(), id, d.time()))
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := sitDown(t)
			id := d.newEntry().write("original").save.Entry
			late := d.edit(id)
			d.must(d.Delete(t.Context(), id, d.time()))
			first := late.writeTooLate("mine")
			change(d, first.Entry)
			if got := must(d.NotYetTold())(t); got != nil {
				t.Errorf("not told yet: %+v", got)
			}
			second := late.writeTooLate("mine, continued")
			if first == second || d.entry(first.Entry).Text != "mine, edited" || d.entry(second.Entry).Text != "mine, continued" {
				t.Errorf("kept at %+v and %+v", first, second)
			}
		})
	}
}

// A new entry with the text of another tab in its past versions cannot just disappear.
func TestEmptiedNewEntryKeepsTextFromAnotherTab(t *testing.T) {
	d := sitDown(t)
	tab := d.newEntry().write("one")
	late := d.edit(tab.save.Entry)
	tab.write("two")
	late.writeTooLate("mine")
	tab.write("")
	d.expect("Recently deleted", d.deleted(), "2026-12-25 two")
	d.expect("past versions", d.pastTexts(tab.save.Entry), "mine")
}

func TestSessionStartsAgainAfterTheEntryWasChangedElsewhere(t *testing.T) {
	d := sitDown(t)
	id := d.newEntry().write("one").save.Entry
	first := d.edit(id).write("two")
	d.edit(id).write("three")
	first.save.Base = d.entry(id).Revision // it loads the newer version
	first.write("four").write("")
	d.expect("Recently deleted", d.deleted(), "2026-12-25 three")
	d.expect("past versions", d.pastTexts(id), "two", "one")
}

func TestDeletingAndRestoring(t *testing.T) {
	d := sitDown(t)
	tab := d.newEntry().write("one")
	tab.move("2026-12-20")
	id := tab.save.Entry
	d.edit(id).write("two")
	edited, revision := d.now, d.entry(id).Revision
	d.newEntry().write("another")

	for range 2 {
		d.must(d.Delete(t.Context(), id, d.time()))
	}
	deletedAt := d.now.Add(-time.Minute)
	for range 2 {
		d.expect("its day", d.texts("2026-12-20"))
		d.expect("Recently deleted", d.deleted(), "2026-12-20 two")
		d.expect("past versions", d.pastTexts(id), "one")
		if e := d.entry(id); !e.Deleted.Equal(deletedAt) || e.Revision == revision || !d.LastChange().Equal(deletedAt) {
			t.Errorf("deleted at %v, last change %v, want %v", e.Deleted, d.LastChange(), deletedAt)
		}
		d.lock()
	}
	for range 2 {
		d.must(d.Restore(t.Context(), id, d.time()))
	}
	for range 2 {
		d.expect("its day", d.texts("2026-12-20"), "two")
		d.expect("Recently deleted", d.deleted())
		d.expect("past versions", d.pastTexts(id), "one")
		if e := d.entry(id); !e.Edited.Equal(edited) || !e.Deleted.IsZero() {
			t.Errorf("edited %v, want %v", e.Edited, edited)
		}
		d.lock()
	}

	if err := d.DeleteForGood(t.Context(), id, d.time()); !errors.Is(err, securestore.ErrNotFound) {
		t.Errorf("deleting an entry for good that is not in Recently deleted: %v", err)
	}
	d.must(d.Delete(t.Context(), id, d.time()))
	for range 2 {
		d.must(d.DeleteForGood(t.Context(), id, d.time()))
	}
	useStoreAfter(d, func(records map[string]int) {
		if want := map[string]int{string(today): 1}; !maps.Equal(records, want) {
			t.Errorf("records: %v, want %v", records, want)
		}
	})
	for action, err := range map[string]error{
		"deleting":  d.Delete(t.Context(), id, d.time()),
		"restoring": d.Restore(t.Context(), id, d.time()),
		"reading":   func() error { _, err := d.Entry(id); return err }(),
	} {
		if !errors.Is(err, securestore.ErrNotFound) {
			t.Errorf("%s an entry that is gone: %v", action, err)
		}
	}
	d.expectToday("another")
}

func TestRecentlyDeletedShowsTheLatestFirst(t *testing.T) {
	d := sitDown(t)
	var ids []securestore.ID
	for _, text := range []string{"# one\n\nand more", "two", "three"} {
		ids = append(ids, d.newEntry().write(text).save.Entry)
	}
	for _, i := range []int{1, 0, 2} {
		d.must(d.Delete(t.Context(), ids[i], d.time()))
	}
	d.expect("Recently deleted", d.deleted(), "2026-12-25 three", "2026-12-25 one", "2026-12-25 two")
}

func TestRestoringAPastVersion(t *testing.T) {
	d := sitDown(t)
	id := d.newEntry().write("one").save.Entry
	open := d.edit(id).write("two")
	version := func(text string) securestore.ID {
		t.Helper()
		for _, p := range must(d.PastVersions(id))(t).Reveal() {
			if must(d.PastVersion(p.ID))(t).Reveal().Text == text {
				return p.ID
			}
		}
		t.Fatalf("there is no past version %q", text)
		return securestore.ID{}
	}
	one := version("one")
	for range 2 { // the second time, there is nothing to do
		d.must(d.RestorePastVersion(t.Context(), one, d.time()))
	}
	for range 2 {
		d.expectToday("one")
		d.expect("past versions", d.pastTexts(id), "two", "one")
		if e := d.entry(id); !e.Edited.Equal(d.now.Add(-time.Minute)) {
			t.Errorf("edited %v", e.Edited)
		}
		d.lock()
	}
	open.writeTooLate("two and a half")
	d.must(d.RestorePastVersion(t.Context(), version("two and a half"), d.time()))
	d.expectToday("two and a half")
	d.expect("past versions", d.pastTexts(id), "one", "two and a half", "two", "one")
	if got := must(d.NotYetTold())(t); len(got) != 1 {
		t.Errorf("not told yet: %+v", got)
	}

	d.must(d.Delete(t.Context(), id, d.time()))
	if err := d.RestorePastVersion(t.Context(), one, d.time()); !errors.Is(err, securestore.ErrNotFound) {
		t.Errorf("restoring a past version of a deleted entry: %v", err)
	}
	d.must(d.Restore(t.Context(), id, d.time()))
	for range 2 {
		d.must(d.ClearPastVersions(t.Context(), id, d.time()))
	}
	d.lock()
	d.expect("past versions", d.pastTexts(id))
	d.expectToday("two and a half")
	if err := d.RestorePastVersion(t.Context(), one, d.time()); !errors.Is(err, securestore.ErrNotFound) {
		t.Errorf("restoring a past version that was cleared: %v", err)
	}
}

// The record of a tag can be damaged, for example.
func TestAttachmentsAndUnknownTagsStayWithTheirText(t *testing.T) {
	d := sitDown(t)
	id := d.newEntry().write("one").save.Entry
	const with = `"tags":["0123456789abcdef0123456789abcdef"],"attachments":["fedcba9876543210fedcba9876543210"]`
	d.changeRecord(id, `"tags":[],"attachments":[]`, with)
	d.edit(id).write("two")
	d.must(d.Delete(t.Context(), id, d.time()))
	d.must(d.Restore(t.Context(), id, d.time()))
	d.must(d.RestorePastVersion(t.Context(), must(d.PastVersions(id))(t).Reveal()[0].ID, d.time()))
	d.edit(id).write("") // the attachment is still there
	d.expectToday("")
	closeJournal(t, d.Journal)
	useStore(t, d.paths, func(store *securestore.Store) error {
		count := 0
		for record, err := range store.Records() {
			if err != nil {
				return err
			}
			if count++; !strings.Contains(string(record.Content()), with) {
				t.Errorf("%s has lost something: %s", record.Description(), record.Content())
			}
		}
		if count != 4 {
			t.Errorf("%d records", count)
		}
		return nil
	})
	d.open()
}

func TestCleaningUpAfter30Days(t *testing.T) {
	const days30 = 30 * 24 * time.Hour
	for name, test := range map[string]struct {
		after time.Duration
		gone  bool
	}{
		"just before 30 days":      {days30 - time.Millisecond, false},
		"after exactly 30 days":    {days30, true},
		"later":                    {days30 + time.Hour, true},
		"if the clock is set back": {-1000 * time.Hour, false},
	} {
		t.Run(name, func(t *testing.T) {
			d := sitDown(t)
			d.zone = 9 * 60
			live := d.newEntry().write("live")
			changed := d.newEntry().write("one").save.Entry
			deleted := d.newEntry().write("deleted").save.Entry
			d.edit(changed).write("two")
			d.now = d.now.Add(-time.Minute)
			d.must(d.Delete(t.Context(), deleted, d.time()))
			since, lastChange := d.now, d.LastChange()

			d.now = since.Add(test.after)
			for range 2 {
				d.lock()
				d.expectToday("live", "two")
				if test.gone {
					d.expect("past versions", d.pastTexts(changed))
					d.expect("Recently deleted", d.deleted())
				} else {
					d.expect("past versions", d.pastTexts(changed), "one")
					d.expect("Recently deleted", d.deleted(), "2026-12-25 deleted")
				}
				if !d.LastChange().Equal(lastChange) {
					t.Errorf("the last change was at %v, want %v", d.LastChange(), lastChange)
				}
			}
			d.edit(live.save.Entry).write("still works")
		})
	}
}

func TestDeletedEntryWaitsForItsPastVersions(t *testing.T) {
	d := sitDown(t)
	id := d.newEntry().write("one").save.Entry
	d.now = d.now.Add(48 * time.Hour)
	d.edit(id).write("two")
	d.now = d.now.Add(-24 * time.Hour) // the clock was wrong
	d.must(d.Delete(t.Context(), id, d.time()))
	d.now = d.now.Add(journal.KeepFor)
	d.lock()
	d.expect("Recently deleted", d.deleted(), "2026-12-25 two")
	d.expect("past versions", d.pastTexts(id), "one")
	d.now = d.now.Add(24 * time.Hour)
	d.lock()
	d.expect("Recently deleted", d.deleted())
}

func TestTextFromAnOutOfDateTabStaysUntilTheWriterIsTold(t *testing.T) {
	d := sitDown(t)
	id := d.newEntry().write("original").save.Entry
	late := d.edit(id)
	d.edit(id).write("newer")
	kept := []journal.KeptAt{late.writeTooLate("mine")}
	d.must(d.Delete(t.Context(), id, d.time()))
	copied := d.edit(d.newEntry().write("copied").save.Entry)
	d.must(d.Delete(t.Context(), copied.save.Entry, d.time()))
	kept = append(kept, copied.writeTooLate("kept as an entry"))
	d.must(d.Delete(t.Context(), kept[1].Entry, d.time()))
	d.now = d.now.Add(2 * journal.KeepFor)
	for range 2 {
		d.lock()
		d.expect("past versions", d.pastTexts(id), "mine")
		d.expect("Recently deleted", d.deleted(), "2026-12-25 kept as an entry", "2026-12-25 newer")
		if got := must(d.NotYetTold())(t); len(got) != len(kept) || !slices.Contains(got, kept[0]) || !slices.Contains(got, kept[1]) {
			t.Errorf("not told yet: %+v, want %+v", got, kept)
		}
	}
	d.must(d.MarkTold(t.Context(), kept))
	d.lock()
	d.expect("past versions", d.pastTexts(id))
	d.expect("Recently deleted", d.deleted())
}

func TestDamagedJournalCanBeReadButNotChanged(t *testing.T) {
	d := sitDown(t)
	intact := d.newEntry().write("intact").save.Entry
	d.edit(intact).write("still intact")
	deleted := d.newEntry().write("deleted").save.Entry
	d.must(d.Delete(t.Context(), deleted, d.time()))
	damaged := d.newEntry().write("damaged").save.Entry
	past := must(d.PastVersions(intact))(t).Reveal()[0].ID
	closeJournal(t, d.Journal)
	change(t, d.paths, fmt.Sprintf(`UPDATE records SET data = x'00' WHERE id = x'%s'`, damaged))
	d.now = d.now.Add(2 * journal.KeepFor)
	d.open()

	if d.Damage() != (journal.Damage{Items: 1}) {
		t.Errorf("the damage is %+v", d.Damage())
	}
	_, saveErr := d.edit(intact).try("changed")
	for action, err := range map[string]error{
		"saving":                   saveErr,
		"deleting":                 d.Delete(t.Context(), intact, d.time()),
		"restoring":                d.Restore(t.Context(), deleted, d.time()),
		"deleting for good":        d.DeleteForGood(t.Context(), deleted, d.time()),
		"restoring a past version": d.RestorePastVersion(t.Context(), past, d.time()),
		"clearing past versions":   d.ClearPastVersions(t.Context(), intact, d.time()),
	} {
		if !errors.Is(err, securestore.ErrDamaged) {
			t.Errorf("%s: %v", action, err)
		}
	}
	d.expectToday("still intact")
	d.expect("past versions", d.pastTexts(intact), "intact")
	d.expect("Recently deleted", d.deleted(), "2026-12-25 deleted")
}

func TestRecordsThatCannotBeUnderstoodAreLeftAlone(t *testing.T) {
	d := sitDown(t)
	d.newEntry().write("fine")
	closeJournal(t, d.Journal)
	const (
		start = `{"kind":"entry","text":"text","dialect":"commonmark-0.31.2+strikethrough+tasklist","tags":[],"attachments":[],`
		date  = `"date":"2026-12-25",`
		times = `"created":"2020-01-01T00:00:00Z","edited":"2020-01-01T00:00:00Z"`
	)
	contents := []string{
		`"Only a text"`, `{}`, `{"kind":"something else"}`,
		start + times + `}`,
		start + `"date":"2026-02-30",` + times + `}`,
		start + date + `"created":"2020-01-01T00:00:00Z"}`,
		start + date + `"created":"yesterday","edited":"2020-01-01T00:00:00Z"}`,
		strings.Replace(start, "0.31.2", "0.99", 1) + date + times + `}`,
		strings.Replace(start, `"text":"text"`, `"text":["text"]`, 1) + date + times + `,"deleted":"2020-01-01T00:00:00Z"}`,
		`{"kind":"past version","entry":"0123456789abcdef0123456789abcdef","text":"text","dialect":"commonmark-0.31.2+strikethrough+tasklist","edited":"2020-01-01T00:00:00Z"}`,
		`{"kind":"tag","color":"red"}`, `{"kind":"tag","name":" "}`, `{"kind":"tag","name":"Work","color":"beige"}`, `{"kind":"tag","name":["Work"]}`,
		`{"kind":"past version","text":"text","dialect":"commonmark-0.31.2+strikethrough+tasklist","edited":"2020-01-01T00:00:00Z","kept":"2020-01-01T00:00:00Z"}`,
	}
	useStore(t, d.paths, func(store *securestore.Store) error {
		return store.Update(t.Context(), now, func(tx *securestore.Tx) (err error) {
			for _, content := range contents {
				err = errors.Join(err, tx.Put(securestore.NewID(), "strange", []byte(content)))
			}
			return err
		})
	})
	d.open()
	d.expectToday("fine")
	d.expect("Recently deleted", d.deleted())
	if tags := d.tags(); len(tags.Tags)+len(tags.Deleted) > 0 {
		t.Errorf("found %+v", tags)
	}
	d.newEntry().write("still works")
	useStoreAfter(d, func(records map[string]int) {
		if records["strange"] != len(contents) {
			t.Errorf("records: %v", records)
		}
	})
}

func TestRecordsAreAsTheFormatDocumentSays(t *testing.T) {
	d := sitDown(t)
	d.now, d.zone = time.Date(2026, 12, 25, 2, 14, 0, 0, time.UTC), -5*60
	tab := d.newEntry()
	tab.save.Date = "2026-12-24"
	tab.write("A quiet day.")
	late := d.edit(tab.save.Entry)
	d.edit(tab.save.Entry).write("A quiet day at the lake.")
	late.writeTooLate("A quiet day at home.")
	d.must(d.Delete(t.Context(), tab.save.Entry, d.time()))
	d.tagged("", "Lake")
	lake := d.tag("Lake")
	d.mustAll(d.ChangeTag(t.Context(), journal.TagChange{ID: lake, Color: hide("blue"), Emoji: hide("🦌")}, d.time()), d.deleteTag("Lake"))
	closeJournal(t, d.Journal)
	document := string(must(os.ReadFile("../../docs/format.md"))(t))
	document = strings.ReplaceAll(document, "\n  ", "")
	descriptions := make(map[string]int)
	useStore(t, d.paths, func(store *securestore.Store) error {
		for record, err := range store.Records() {
			if err != nil {
				return err
			}
			content := strings.NewReplacer(tab.save.Entry.String(), "202122232425262728292a2b2c2d2e2f", lake.String(), "303132333435363738393a3b3c3d3e3f").Replace(string(record.Content()))
			if !strings.Contains(document, "= "+content+"\n") {
				t.Errorf("this is not in the format document: %s", content)
			}
			descriptions[record.Description()]++
		}
		return nil
	})
	if want := map[string]int{"2026-12-24": 1, "past version": 2, "2026-12-25": 1, "tag": 1}; !maps.Equal(descriptions, want) {
		t.Errorf("descriptions: %v, want %v", descriptions, want)
	}
	d.open()
}

func TestContentPrintsAsHidden(t *testing.T) {
	const private = "Zugspitze"
	const day journal.Date = "1987-06-05"
	d := sitDown(t)
	tab := d.newEntry()
	tab.save.Date = day
	tab.write(private)
	d.edit(tab.save.Entry).write(private + "!")
	tab.writeTooLate(private + "?")
	d.edit(tab.save.Entry).write("")
	d.must(d.Delete(t.Context(), tab.save.Entry, d.time()))
	tab.save.NewTags = hideAll(private)
	_, addressErr := tab.try("[a](file:///" + private + ")")
	tagged := d.tagged("", private)
	last := must(tagged.send())(t)
	tagID := d.tag(private)
	change := journal.TagChange{ID: tagID, Name: hide(private + "\n"), Emoji: hide(private)}
	tagErr := d.ChangeTag(t.Context(), change, now)
	d.newEntry().retag("Work")
	takenErr := d.rename("Work", private)
	_, dateErr := d.Save(t.Context(), journal.Save{Date: "05/06/1987 " + private}, now)
	jsonErr := json.Unmarshal([]byte(`{"date":"`+private+`"}`), new(journal.Save))
	for name, value := range map[string]any{
		"journal":          d.Journal,
		"journal inside":   struct{ J *journal.Journal }{d.Journal},
		"save":             tab.save,
		"entry":            must(d.Entry(tab.save.Entry))(t),
		"day":              must(d.Day(day, nil))(t),
		"past versions":    must(d.PastVersions(tab.save.Entry))(t),
		"Recently deleted": must(d.RecentlyDeleted(nil))(t),
		"date":             day,
		"range":            journal.Range{From: day, To: day, Text: securestore.Hide(private)},
		"list":             must(d.List(t.Context(), journal.Range{}, nil))(t),
		"calendar":         must(d.Days(day, today))(t),
		"tags":             must(d.Tags())(t),
		"past version":     must(d.PastVersion(must(d.PastVersions(tab.save.Entry))(t).Reveal()[0].ID))(t),
		"tag change":       change,
		"tag error":        tagErr,
		"name error":       takenErr,
		"address error":    addressErr,
		"address":          errors.Unwrap(fmt.Errorf("%w", addressErr)),
		"saved":            last,
		"invalid save":     dateErr,
	} {
		for _, format := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x"} {
			for _, printed := range []string{fmt.Sprintf(format, value), fmt.Errorf("saving "+format+": %w", value, errors.ErrUnsupported).Error()} {
				for _, secret := range []string{private, fmt.Sprintf("%x", private), string(day)} {
					if strings.Contains(printed, secret) {
						t.Errorf("%s as %s: %s", name, format, printed)
					}
				}
			}
		}
	}
	if jsonErr == nil || strings.Contains(jsonErr.Error(), private) {
		t.Errorf("JSON with a wrong date: %v", jsonErr)
	}
}
