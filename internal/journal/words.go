package journal

import (
	"iter"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// word is a word in the form that search compares, without capitals and accents. In scripts without spaces between words, and in
// Korean, which adds endings to words, each character forms a word with the next one, and the last character forms one alone. So 北京都 is
// found as the phrase "北京 京都", and 北 as the beginning of a word.
type word struct {
	text       string
	start, end int // the bytes of the original text that the word comes from
}

func wordsIn(text string) iter.Seq[word] {
	return func(yield func(word) bool) {
		var current []byte
		var kind runeKind // of what is in current
		var start, end int
		finish := func() bool {
			return len(current) == 0 || yield(word{string(current), start, end})
		}
		for at, next := 0, 0; at < len(text); at = next {
			next = at + 1
			folded := text[at:next]
			if text[at] >= utf8.RuneSelf || next < len(text) && text[next] >= utf8.RuneSelf {
				next = at + norm.NFKC.NextBoundaryInString(text[at:], true)
				folded = fold(text[at:next])
			}
			for _, r := range folded {
				last := kind
				if r, kind = classify(r); kind == ignored {
					kind = last
					continue
				} else if kind != inWord || last != inWord {
					if kind == paired && last == paired {
						current, end = utf8.AppendRune(current, r), next
					}
					if !finish() {
						return
					}
					current = current[:0]
				}
				if kind == separator {
					continue
				}
				if len(current) == 0 {
					start = at
				}
				current, end = utf8.AppendRune(current, r), next
			}
		}
		finish()
	}
}

type runeKind int

const (
	separator runeKind = iota
	inWord
	paired
	symbol
	ignored // such as a soft hyphen
)

// classify also makes ASCII letters small.
func classify(r rune) (rune, runeKind) {
	switch {
	case 'A' <= r && r <= 'Z':
		return r + 'a' - 'A', inWord
	case 'a' <= r && r <= 'z' || '0' <= r && r <= '9':
		return r, inWord
	case r < utf8.RuneSelf:
		return r, separator
	case unicode.Is(unicode.Cf, r):
		return r, ignored
	case unicode.Is(unicode.So, r):
		return r, symbol
	case !unicode.In(r, unicode.L, unicode.N, unicode.M):
		return r, separator
	case r == 'ー' || unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul, unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar):
		return r, paired
	}
	return r, inWord
}

var plainLetters = strings.NewReplacer("ß", "ss", "æ", "ae", "œ", "oe", "ø", "o", "ł", "l", "đ", "d", "ð", "d", "þ", "th", "ħ", "h", "ŧ", "t", "ı", "i", "ς", "σ")

// fold makes characters equal that differ only in capitals, accents or width.
func fold(text string) string {
	withoutAccents := strings.Map(func(r rune) rune {
		isKana := r == '\u3099' || r == '\u309a' // these make another letter
		if unicode.Is(unicode.Mn, r) && unicode.In(r, unicode.Inherited, unicode.Hebrew) && !isKana {
			return -1
		}
		return r
	}, norm.NFKD.String(text))
	return norm.NFC.String(plainLetters.Replace(strings.ToLower(withoutAccents)))
}

func isPaired(word string) bool {
	r, _ := utf8.DecodeRuneInString(word)
	_, kind := classify(r)
	return kind == paired
}
