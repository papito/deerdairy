package securestore

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"
)

func TestNewRecoveryKeyReadsBack(t *testing.T) {
	first, second := NewRecoveryKey(), NewRecoveryKey()
	if first.value() == second.value() {
		t.Error("the same key twice")
	}
	code := first.Reveal()
	if !regexp.MustCompile(`^([0-9A-HJKMNP-TV-Z]{4}-){6}[0-9A-HJKMNP-TV-Z]{4}$`).MatchString(code) {
		t.Errorf("written as %s", code)
	}
	if parsed, err := ParseRecoveryKey(code); err != nil || parsed.value() != first.value() {
		t.Errorf("did not read back as the same key: %v", err)
	}
}

func TestRecoveryKeyMatchesTheFormatDocument(t *testing.T) {
	if check := crc12([]byte("123456789")); check != 0xb34 {
		t.Errorf("check of 123456789: got %03x", check)
	}

	recoveryKey, err := ParseRecoveryKey(example(t, "recovery key"))
	if err != nil {
		t.Fatal(err)
	}
	if got := recoveryKey.value(); !bytes.Equal(got[:], exampleBytes(t, "random bits")) {
		t.Errorf("random bits: got %x", got)
	}
	if got := fmt.Sprintf("%03x", crc12(exampleBytes(t, "random bits"))); got != example(t, "check") {
		t.Errorf("check: got %s", got)
	}
	if got := recoveryKey.Reveal(); got != example(t, "recovery key") {
		t.Errorf("recovery key: got %s", got)
	}
	private, err := recoveryKey.privateKey().Bytes()
	if err != nil || !bytes.Equal(private, exampleBytes(t, "private key")) {
		t.Errorf("private key: got %x, %v", private, err)
	}
	if got := sha256.Sum256(recoveryKey.publicKey()); !bytes.Equal(got[:], exampleBytes(t, "SHA-256 of the public key")) {
		t.Errorf("SHA-256 of the public key: got %x", got)
	}
}

func TestRecoveryKeyCanBeTypedInDifferentWays(t *testing.T) {
	code := example(t, "recovery key")
	want, err := ParseRecoveryKey(code)
	if err != nil {
		t.Fatal(err)
	}
	for name, typed := range map[string]string{
		"lowercase":                    strings.ToLower(code),
		"no dashes":                    strings.ReplaceAll(code, "-", ""),
		"spaces and line breaks":       " " + strings.ReplaceAll(code, "-", " \r\n\t") + "\n",
		"dashes from a word processor": strings.ReplaceAll(code, "-", " – "),
		"letter O for zero":            strings.ReplaceAll(code, "0", "O"),
		"lowercase o for zero":         strings.ReplaceAll(code, "0", "o"),
		"letter I for one":             strings.ReplaceAll(code, "1", "I"),
		"lowercase L for one":          strings.ReplaceAll(code, "1", "l"),
	} {
		if typed == code {
			t.Errorf("%s: the example has nothing to replace", name)
		}
		if got, err := ParseRecoveryKey(typed); err != nil || got.value() != want.value() {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestMistypedRecoveryKeyIsExplained(t *testing.T) {
	code := example(t, "recovery key") // VT9C-960W-YZZG-D1QQ-NQBC-8KF0-DZ0N
	plain := strings.ReplaceAll(code, "-", "")
	for name, test := range map[string]struct {
		typed string
		want  RecoveryKeyTypoError
	}{
		"empty":                          {"", RecoveryKeyTypoError{}},
		"only dashes":                    {"------", RecoveryKeyTypoError{}},
		"a letter that is not used":      {"u" + code[1:] + "uU", RecoveryKeyTypoError{Unusable: "uU"}},
		"punctuation":                    {"!" + code[1:18] + "?" + code[19:], RecoveryKeyTypoError{Unusable: "!?"}},
		"another alphabet":               {"Я" + code[1:], RecoveryKeyTypoError{Unusable: "Я"}},
		"a zero byte":                    {"\x00" + code[1:], RecoveryKeyTypoError{Unusable: "\x00"}},
		"first group too short":          {code[1:], RecoveryKeyTypoError{Group: 1, Characters: 3}},
		"third group too long":           {code[:12] + "Z" + code[12:], RecoveryKeyTypoError{Group: 3, Characters: 5}},
		"two groups wrong":               {code[:8] + code[9:14] + "7" + code[14:], RecoveryKeyTypoError{Group: 2, Characters: 3}},
		"without dashes, one missing":    {plain[1:], RecoveryKeyTypoError{Characters: 27}},
		"without dashes, one too many":   {plain + "0", RecoveryKeyTypoError{Characters: 29}},
		"a group missing":                {code[5:], RecoveryKeyTypoError{Characters: 24}},
		"the code twice":                 {code + code, RecoveryKeyTypoError{Characters: 56}},
		"one wrong character":            {"W" + code[1:], RecoveryKeyTypoError{}},
		"two swapped characters":         {"TV" + code[2:], RecoveryKeyTypoError{}},
		"two swapped groups":             {code[5:10] + code[:5] + code[10:], RecoveryKeyTypoError{}},
		"right length, but wrong groups": {code[:3] + "-" + code[3:4] + code[5:], RecoveryKeyTypoError{Group: 1, Characters: 3}},
	} {
		_, err := ParseRecoveryKey(test.typed)
		if got := new(RecoveryKeyTypoError); !errors.As(err, &got) || *got != test.want {
			t.Errorf("%s: %#v", name, err)
		}
	}
}

// A 12-bit check misses about 1 in 4,096 random mistakes, but this one must notice every mistake in
// one or two characters, including two swapped characters.
func TestEveryMistakeInOneOrTwoCharactersIsNoticed(t *testing.T) {
	const alphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	code := []byte(strings.ReplaceAll(example(t, "recovery key"), "-", ""))

	noticed := func(typed []byte) {
		if _, err := ParseRecoveryKey(string(typed)); err == nil {
			t.Fatalf("accepted %s, but the code is %s", typed, code)
		}
	}
	for i := range code {
		for _, first := range []byte(alphabet) {
			if first == code[i] {
				continue
			}
			typed := bytes.Clone(code)
			typed[i] = first
			noticed(typed)
			for j := i + 1; j < len(code); j++ {
				for _, second := range []byte(alphabet) {
					if second != code[j] {
						typed[j] = second
						noticed(typed)
					}
				}
				typed[j] = code[j]
			}
		}
	}
}
