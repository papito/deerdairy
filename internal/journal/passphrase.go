package journal

import (
	"crypto/rand"
	_ "embed"
	"errors"
	"math/big"
	"strings"
	"sync"
	"unicode"

	"github.com/papito/deerdairy/internal/securestore"
	"golang.org/x/text/unicode/norm"
)

var (
	ErrPassphraseTooShort = errors.New("the passphrase is too short")
	ErrPassphraseCommon   = errors.New("the passphrase is one that many people use")
	ErrPassphraseRepeats  = errors.New("the passphrase repeats itself")
	ErrPassphraseSequence = errors.New("the passphrase is a simple sequence")
)

const (
	minCharacters = 15
	// minSurprises is how many characters must not be predictable from the one before them.
	minSurprises   = 8
	generatedWords = 6
)

// ChosenPassphrase is a passphrase that is good enough for a new journal, or to replace another one. Only ChoosePassphrase
// makes it. Opening a journal has no such rules.
type ChosenPassphrase struct{ passphrase securestore.Passphrase }

func ChoosePassphrase(text string) (chosen ChosenPassphrase, err error) {
	if err := checkPassphrase([]rune(norm.NFC.String(text))); err != nil {
		return chosen, err
	}
	chosen.passphrase, err = securestore.NewPassphrase(text)
	return chosen, err
}

func checkPassphrase(text []rune) error {
	if countCharacters(text) < minCharacters {
		return ErrPassphraseTooShort
	}
	plain := []rune(strings.ToLower(string(text)))
	if letters := []rune(lettersAndDigits(string(plain))); len(letters)*2 >= len(plain) {
		plain = letters
	}
	if common := commonPassphrases(); common[string(plain)] || common[strings.TrimFunc(string(plain), unicode.IsDigit)] {
		return ErrPassphraseCommon
	}
	if repeatsShortText(plain) || countSurprises(plain, func(a, b rune) bool { return a == b }) < minSurprises {
		return ErrPassphraseRepeats
	}
	if countSurprises(plain, areNeighbors) < minSurprises {
		return ErrPassphraseSequence
	}
	return nil
}

// countCharacters counts what the writer sees as characters: accents and the parts of a joined emoji do not count.
func countCharacters(text []rune) (count int) {
	const joiner = '\u200d'
	for i, r := range text {
		isEmojiColor := r >= 0x1f3fb && r <= 0x1f3ff
		if !unicode.In(r, unicode.M, unicode.Cf) && !isEmojiColor && (i == 0 || text[i-1] != joiner) {
			count++
		}
	}
	return count
}

func lettersAndDigits(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.In(r, unicode.L, unicode.M, unicode.N) {
			return r
		}
		return -1
	}, text)
}

func repeatsShortText(text []rune) bool {
	for length := 1; length < minCharacters && length*2 <= len(text); length++ {
		repeats := true
		for i := length; i < len(text) && repeats; i++ {
			repeats = text[i] == text[i-length]
		}
		if repeats {
			return true
		}
	}
	return false
}

func countSurprises(text []rune, isPredictable func(before, r rune) bool) (count int) {
	for i, r := range text {
		if i == 0 || !isPredictable(text[i-1], r) {
			count++
		}
	}
	return count
}

// These are in addition to neighbors in an alphabet.
var keyboardRows = []string{
	"1234567890", "!@#$%^&*()_+", "qwertyuiop", "asdfghjkl", "zxcvbnm", "qwertzuiop", "yxcvbnm", "azertyuiop",
	"qsdfghjklm", "wxcvbn", "йцукенгшщзхъ", "фывапролджэ", "ячсмитьбю",
}

func areNeighbors(a, b rune) bool {
	if a-b >= -1 && a-b <= 1 {
		return true
	}
	for _, row := range keyboardRows {
		if strings.Contains(row, string([]rune{a, b})) || strings.Contains(row, string([]rune{b, a})) {
			return true
		}
	}
	return false
}

//go:embed words/common/passphrases.txt
var commonText string

var commonPassphrases = sync.OnceValue(func() map[string]bool {
	common := make(map[string]bool)
	for line := range strings.Lines(commonText) {
		common[strings.TrimSpace(line)] = true
	}
	return common
})

//go:embed words/eff/words.txt
var wordsText string

// GeneratePassphrase returns six random words, which hold about 77 random bits.
func GeneratePassphrase() securestore.Hidden[string] {
	words := strings.Fields(wordsText)
	chosen := make([]string, generatedWords)
	for i := range chosen {
		number, err := rand.Int(rand.Reader, big.NewInt(int64(len(words))))
		if err != nil {
			panic(err) // crypto/rand never fails
		}
		chosen[i] = words[number.Int64()]
	}
	return securestore.Hide(strings.Join(chosen, " "))
}
