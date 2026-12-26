package journal_test

import (
	"strings"
	"testing"
)

// Save refuses images, so this one is put into the journal without it.
func TestFirstLineIsNotTheDescriptionOfAnImage(t *testing.T) {
	d := sitDown(t)
	id := d.newEntry().write("The lake").save.Entry
	d.changeRecord(id, `"text":"`, `"text":"![a lake](attachments/1.jpg)\n\n`)
	d.must(d.Delete(t.Context(), id, d.time()))
	d.expect("Recently deleted", d.deleted(), "2026-12-25 The lake")
}

func TestFirstLine(t *testing.T) {
	d := sitDown(t)
	for text, want := range map[string]string{
		"A quiet day.\n\nMore.":                            "A quiet day.",
		"\n\n# A *quiet* day #\nMore":                      "A quiet day",
		"One line\nand the same paragraph  \nand more":     "One line and the same paragraph and more",
		"***\n\n- [ ] ~~Milk~~ and **tea**\n- Bread":       "Milk and tea",
		"1. First\n2. Second":                              "First",
		"> > A quote\n> > goes on\n\nEnd":                  "A quote goes on",
		"-\n- after an empty item":                         "after an empty item",
		"[The *lake*](https://example.com \"title\")":      "The lake",
		"<https://example.com> and `a * b  c`":             "https://example.com and a * b c",
		"Fish &amp; chips \\*fresh\\* &lt;b> &#x1F98C; \\": "Fish & chips *fresh* <b> 🦌 \\",
		"&amp;lt;":                      "&lt;",
		"`&amp; \\*`":                   "&amp; \\*",
		"<b>bold</b> <script>":          "<b>bold</b> <script>",
		"<div>\n\nText":                 "<div>",
		"| a | b |\n|---|---|\n| 1 | 2": "| a | b | |---|---| | 1 | 2",
		"```go\n\nfunc main() {\n```":   "func main() {",
		"    * code *":                  "* code *",
		"e\u0301t\u00e9 日記\ttab":        "e\u0301t\u00e9 日記 tab",
		"***":                           "",
		strings.Repeat("🦌 ", 400):       strings.Repeat("🦌 ", 150),
	} {
		id := d.newEntry().write(text).save.Entry
		d.must(d.Delete(t.Context(), id, d.time()))
		listed := must(d.RecentlyDeleted(nil))(t).Reveal().Entries
		if got := listed[0].FirstLine; got != want {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
}
