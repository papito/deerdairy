package export

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestUnsafeNamesAreAdjusted(t *testing.T) {
	long := strings.Repeat("é", 200)
	for name, want := range map[string]string{
		"2026-12-24.md":           "2026-12-24.md",
		"Lake at dawn (2).jpeg":   "Lake at dawn (2).jpeg",
		`a<b>c:d"e/f\g|h?i*j.txt`: "a_b_c_d_e_f_g_h_i_j.txt",
		"line\nbreak\tand\x00.md": "line_break_and_.md",
		"not text \xff.md":        "not text _.md",
		"lake\u202Egpj\u0085.exe": "lake_gpj_.exe",
		"ends with a dot. . ":     "ends with a dot",
		"":                        "_",
		"..":                      "_",
		"CON":                     "_CON",
		"nul.txt":                 "_nul.txt",
		"Aux .tar.gz":             "_Aux .tar.gz",
		"COM1":                    "_COM1",
		"lpt².md":                 "_lpt².md",
		"CONOUT$":                 "_CONOUT$",
		"COM10":                   "COM10",
		"console.md":              "console.md",
		long + ".jpeg":            strings.Repeat("é", 117) + ".jpeg",
		long + ". " + long:        strings.Repeat("é", 120),
	} {
		got := SafeName(name)
		if got != want || len(got) > 240 || !utf8.ValidString(got) {
			t.Errorf("%q became %q, want %q", name, got, want)
		}
	}
}

func TestNamesThatSomeSystemsTakeForTheSameGetANumber(t *testing.T) {
	taken := make(names)
	for _, test := range [][2]string{
		{"2026-12-24.md", "2026-12-24.md"},
		{"2026-12-24.md", "2026-12-24 (2).md"},
		{"2026-12-24.md", "2026-12-24 (3).md"},
		{"2026-12-24 (2).md", "2026-12-24 (2) (2).md"},
		{"Café.JPG", "Café.JPG"},
		{"cafe\u0301.jpg", "cafe\u0301 (2).jpg"},
		{"10\u00b5m.png", "10\u00b5m.png"},
		{"10\u03bcm.png", "10\u03bcm (2).png"},
		{"ΟΔΟΣ", "ΟΔΟΣ"},
		{"οδος", "οδος (2)"},
		{"straße", "straße"},
		{"STRASSE", "STRASSE (2)"},
		{"a:b", "a_b"},
		{"a?b", "a_b (2)"},
		{".hidden", ".hidden"},
		{".hidden", ".hidden (2)"},
	} {
		if got := taken.take(test[0]); got != test[1] {
			t.Errorf("%q became %q, want %q", test[0], got, test[1])
		}
	}
}
