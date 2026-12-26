package journal_test

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/papito/deerdairy/internal/journal"
)

func TestWhichPassphrasesCanBeChosen(t *testing.T) {
	for want, texts := range map[error][]string{
		nil: {
			"seven quiet deer cross the road",
			"a quiet passphrase",
			"fifteen letters",
			"crème brûlée at ½ past 7",
			"three herons 1234 by the lake",
			"kX9$vQ2!mZ7&pL4", // without words
			"#$%&a(=)?!*+;:b", // with hardly any letters
			"семь тихих оленей",
			"七頭の静かな鹿が道を渡って行きました",
			"सात शांत हिरण सड़क पार करते हैं",
			"a passphrase with a password",
			"correct horse battery staples and a deer",
			"dessert first, difficult effects later",
		},
		journal.ErrPassphraseTooShort: {
			"",
			"deer",
			"fourteen chars",
			"a\u0301e\u0301i\u0301o\u0301u\u0301 a\u0301e\u0301i\u0301o\u0301u\u0301", // 11 letters with accents
			"👩‍👩‍👧‍👦👩🏽‍🚀👩‍👩‍👧‍👦👩🏽‍🚀",                                                  // 4 people in 22 code points
			"कि की कु कू के कै",
		},
		journal.ErrPassphraseCommon: {
			"correct horse battery staple",
			"Correct-Horse-Battery-Staple!",
			"to be or not to be",
			"May the Force be with you",
			"passwordpassword",
			"password20262026",
			"2026 iloveyou 2026",
			"Manchester United",
			"1q2w3e4r5t6y7u8i",
			"!!!!password!!!!",
		},
		journal.ErrPassphraseRepeats: {
			strings.Repeat(" ", 15),
			"................",
			"abcabcabcabcabc",
			"hahahahahahahaha",
			"deer deer deer deer",
			"my deer my deer my d",
			"quiet lake quiet lake",
			"aaaa bbbb cccc dddd",
			"🦌🦌🦌🦌🦌🦌🦌🦌🦌🦌🦌🦌🦌🦌🦌",
		},
		journal.ErrPassphraseSequence: {
			"9876543210987654",
			"1 2 3 4 5 6 7 8 9 10",
			"zyxwvutsrqponmlkj",
			"aabbccddeeffgghhii",
			"poiuytrewqlkjhgfdsa",
			"йцукенгшщзфывапролд",
			"!@#$%^&*()_+)(*&^",
			"абвгдежзийклмнопр",
		},
	} {
		for _, text := range texts {
			if _, err := journal.ChoosePassphrase(text); !errors.Is(err, want) || want == nil && err != nil {
				t.Errorf("%q: got %v, want %v", text, err, want)
			}
		}
	}
}

func TestGeneratedPassphrases(t *testing.T) {
	list, err := os.ReadFile("words/eff/words.txt")
	if err != nil {
		t.Fatal(err)
	}
	words := strings.Fields(string(list))
	if slices.Sort(words); len(slices.Compact(words)) != 7776 {
		t.Errorf("the list has %d different words", len(words))
	}
	const count = 5000
	used := make(map[string]int)
	for range count {
		text := journal.GeneratePassphrase().Reveal()
		if _, err := journal.ChoosePassphrase(text); err != nil {
			t.Errorf("%q: %v", text, err)
		}
		chosen := strings.Split(text, " ")
		if len(chosen) != 6 {
			t.Errorf("%q has %d words", text, len(chosen))
		}
		for _, word := range chosen {
			if used[word]++; !slices.Contains(words, word) {
				t.Errorf("%q is not in the list", word)
			}
		}
	}
	// Of 30,000 random words, about 98% of the list appear at least once, and each about 4 times.
	if len(used) < 7400 || len(used) > 7750 {
		t.Errorf("used %d different words", len(used))
	}
	for word, times := range used {
		if times > 20 {
			t.Errorf("used %q %d times", word, times)
		}
	}
}
