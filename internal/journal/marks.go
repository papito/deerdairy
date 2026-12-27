package journal

import (
	"context"
	"maps"
	"slices"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Mark is a part of a text that matches a search. It is counted in UTF-16 code units, like positions in a JavaScript string.
type Mark struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

// Marked is a text with the parts that match a search. They are in order, with other text between them.
type Marked struct {
	Text  string `json:"text"`
	Marks []Mark `json:"marks"`
}

const (
	longestExcerpt = 240 // characters
	beforeMatch    = 60  // the most characters of an excerpt before its first match
	mostNames      = 3   // that a list shows of an entry
)

// match is a matching part of a text, in bytes. sought is the position in the search of what it matches.
type match struct{ start, end, sought int }

// marker finds the same matches in a text as the search index.
type marker struct {
	wanted []sought
	forms  map[string]string // the basic form of each word that may match a word in any form
}

type block struct {
	text  string
	words []word
}

func newBlock(text string) block { return block{text, slices.Collect(wordsIn(text))} }

// mark adds what a list shows only for a search. texts has the text of each entry.
func (x *index) mark(ctx context.Context, wanted []sought, entries []ListedEntry, texts []string) error {
	words, starts := make(map[string]bool), make(map[byte]bool)
	for _, s := range wanted {
		if s.inAnyForm {
			words[s.last()], starts[s.last()[0]] = true, true
		}
	}
	split := func(text string) block {
		b := newBlock(text)
		for _, w := range b.words {
			if starts[w.text[0]] { // only the end of a word depends on its form
				words[w.text] = true
			}
		}
		return b
	}
	blocks, names := make([][]block, len(entries)), make([][]block, len(entries))
	for i, e := range entries {
		for shown := range shownText(texts[i]) {
			blocks[i] = append(blocks[i], split(onOneLine(shown)))
		}
		for _, a := range e.Attachments {
			names[i] = append(names[i], split(a.Name))
		}
	}
	forms, err := x.basicForms(ctx, slices.Collect(maps.Keys(words)))
	if err != nil {
		return err
	}
	m := marker{wanted, forms}
	for i := range entries {
		e := &entries[i]
		line := newBlock(e.FirstLine)
		inLine := m.matches(line)
		e.FirstLineMarks = marksIn(line.text, inLine)
		isShown := make([]bool, len(wanted))
		note(isShown, inLine)
		e.Excerpt = m.excerpt(blocks[i], isShown)
		e.MatchingNames, e.OtherMatchingNames = m.matching(names[i], isShown)
	}
	return nil
}

// matches are sorted by where they start. They can overlap.
func (m marker) matches(b block) (found []match) {
	for i, w := range b.words {
		for n, s := range m.wanted {
			if end, isMatch := m.matchAt(b.words[i:], s); isMatch {
				found = append(found, match{w.start, end, n})
			}
		}
	}
	return found
}

func (m marker) matchAt(words []word, s sought) (end int, isMatch bool) {
	last := len(s.words) - 1
	if len(words) <= last {
		return 0, false
	}
	for i, wanted := range s.words[:last] {
		if words[i].text != wanted {
			return 0, false
		}
	}
	found, wanted := words[last], s.last()
	switch {
	case found.text == wanted, s.inAnyForm && m.forms[found.text] == m.forms[wanted]:
		return found.end, true
	case !s.isBeginning || !strings.HasPrefix(found.text, wanted):
		return 0, false
	case s.endsPaired():
		return words[last+1].start, true // only the first of two characters matches
	}
	return found.end, true
}

// note adds what the matches show of a search. It returns whether anything of it is new.
func note(isShown []bool, found []match) (isNew bool) {
	for _, f := range found {
		isNew = isNew || !isShown[f.sought]
		isShown[f.sought] = true
	}
	return isNew
}

// matching returns the first names that match, and how many others do. Names that match something that is not shown yet come first.
func (m marker) matching(names []block, isShown []bool) (shown []Marked, others int) {
	var rest []Marked
	for _, name := range names {
		found := m.matches(name)
		if len(found) == 0 {
			continue
		}
		marked := Marked{name.text, marksIn(name.text, found)}
		if note(isShown, found) {
			shown = append(shown, marked)
		} else {
			rest = append(rest, marked)
		}
	}
	all := append(shown, rest...)
	shown = all[:min(len(all), mostNames)]
	return shown, len(all) - len(shown)
}

// excerpt returns the text around the first match of something that is not shown yet.
func (m marker) excerpt(blocks []block, isShown []bool) (none Marked) {
	if !slices.Contains(isShown, false) {
		return none
	}
	for _, b := range blocks {
		found := m.matches(b)
		if at := slices.IndexFunc(found, func(f match) bool { return !isShown[f.sought] }); at >= 0 {
			return b.cut(found, found[at].start)
		}
	}
	return none
}

// cut shortens a text to what is around a position, if possible between two words.
func (b block) cut(found []match, around int) Marked {
	earliest := around
	for range beforeMatch {
		_, size := utf8.DecodeLastRuneInString(b.text[:earliest])
		earliest -= size
	}
	start := 0
	if earliest > 0 {
		start = b.words[slices.IndexFunc(b.words, func(w word) bool { return w.start >= earliest })].start
	}
	end := start + len(firstCharacters(b.text[start:], longestExcerpt))
	if end < len(b.text) {
		for _, w := range slices.Backward(b.words) {
			if w.end <= end {
				if w.end > around { // otherwise a very long word has to be cut
					end = w.end
				}
				break
			}
		}
	}
	text, moved := b.text[start:end], -start
	if start > 0 {
		text, moved = "…"+text, moved+len("…")
	}
	var inside []match
	for _, f := range found {
		if f.start < end && f.end > start {
			inside = append(inside, match{max(f.start, start) + moved, min(f.end, end) + moved, f.sought})
		}
	}
	if end < len(b.text) {
		text += "…"
	}
	return Marked{text, marksIn(text, inside)}
}

func marksIn(text string, found []match) (marks []Mark) {
	at, units := 0, 0
	unitsUntil := func(end int) int {
		for _, r := range text[at:end] {
			units += utf16.RuneLen(r)
		}
		at = end
		return units
	}
	for len(found) > 0 {
		start, end := found[0].start, found[0].end
		for found = found[1:]; len(found) > 0 && found[0].start <= end; found = found[1:] {
			end = max(end, found[0].end)
		}
		marks = append(marks, Mark{unitsUntil(start), unitsUntil(end)})
	}
	return marks
}
