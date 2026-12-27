package journal_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/journal"
)

func TestImagesFromElsewhereAndUnusualLinksAreRefused(t *testing.T) {
	d := sitDown(t)
	tab := d.newEntry().write("text")
	photo := d.attach("lake.jpg").String()
	for text, want := range map[string]string{
		"[a](javascript:alert(1))":                             "javascript:alert(1)",
		"[a]( <java script:alert(1)> 'title')":                 "java script:alert(1)",
		"[a](JaVaScRiPt:alert(1))":                             "JaVaScRiPt:alert(1)",
		"[a](javascript&colon;alert(1))":                       "javascript:alert(1)",
		"[a](&#106;avascript&#x3A;alert(1))":                   "javascript:alert(1)",
		"[a](java&Tab;script:alert(1))":                        "java\tscript:alert(1)",
		"[a](java&NewLine;script:alert(1))":                    "java\nscript:alert(1)",
		"[a](&#1;javascript:alert(1))":                         "\x01javascript:alert(1)",
		"[a](\x01javascript:alert(1))":                         "\x01javascript:alert(1)",
		"[a](javascript\\:alert\\(1\\))":                       "javascript:alert(1)",
		"[a](javascript%3Aalert(1))":                           "javascript%3Aalert(1)",
		"[a][b]\n\n[b]: javascript:alert(1)":                   "javascript:alert(1)",
		"[b]: <data:text/html,x> 'title'\n\n> - see [B] there": "data:text/html,x",
		"[b][]\n\n[b]:\nvbscript:x":                            "vbscript:x",
		"<javascript:alert(1)>":                                "javascript:alert(1)",
		"<file:///etc/passwd>":                                 "file:///etc/passwd",
		"# **[a](ftp://example.com)**":                         "ftp://example.com",
		"| [a](blob:x) |":                                      "blob:x",
		"[a](//example.com)":                                   "//example.com",
		"[a](/api/state)":                                      "/api/state",
		"[a](other.md#part)":                                   "other.md#part",
		"[a](attachments/" + photo + ".jpg)":                   "attachments/" + photo + ".jpg",
		"[a](httpsx://example.com)":                            "httpsx://example.com",
		"[a](https)":                                           "https",
		"~~[a](x-https://example.com)~~":                       "x-https://example.com",
		"- [ ] [a\nb](tel:123)":                                "tel:123",
		"[fine](https://example.com) [a](javascript:x)":        "javascript:x",
	} {
		_, err := tab.try(text)
		var refused *journal.AddressError
		if !errors.As(err, &refused) || refused.IsImage || refused.Address.Reveal() != want {
			t.Errorf("%q: %v, %+v", text, err, refused)
		}
	}
	for text, want := range map[string]string{
		"![a](https://example.com/1.png)":                   "https://example.com/1.png",
		"![](//example.com/1.png)":                          "//example.com/1.png",
		"[![a](http://example.com/1.png)](https://b.org)":   "http://example.com/1.png",
		"![a][b]\n\n[b]: https://example.com/1.png":         "https://example.com/1.png",
		"![b]\n\n[b]: data:image/png;base64,AA==":           "data:image/png;base64,AA==",
		"![a](attachments/1.jpg)":                           "attachments/1.jpg",
		"![]()":                                             "",
		"![a](attachments/" + photo + ")":                   "attachments/" + photo,
		"![a](attachments/" + photo + ".jpg?x)":             "attachments/" + photo + ".jpg?x",
		"![a](attachments/" + photo + ".jpg/../1.jpg)":      "attachments/" + photo + ".jpg/../1.jpg",
		"![a](/attachments/" + photo + ".jpg)":              "/attachments/" + photo + ".jpg",
		"![a](https://b.org/attachments/" + photo + ".jpg)": "https://b.org/attachments/" + photo + ".jpg",
	} {
		_, err := tab.try(text)
		var refused *journal.AddressError
		if !errors.As(err, &refused) || !refused.IsImage || refused.Address.Reveal() != want {
			t.Errorf("%q: %v, %+v", text, err, refused)
		}
	}
	d.expectToday("text")
}

func TestOrdinaryWritingIsNeverRefused(t *testing.T) {
	d := sitDown(t)
	tab := d.newEntry()
	for _, text := range []string{
		"[a](https://example.com), [b](HTTP://EXAMPLE.COM/?q=javascript:x) and <https://example.com/a:b>",
		"[a](mailto:me@example.com?subject=a:b) <me@example.com> <MAILTO:me@example.com>",
		"[a](&#104;ttps://example.com) [b](https\\://example.com) [c](< https://example.com>) [d](&#9;https://example.com)",
		"[a][b] and [b]\n\n[b]: https://example.com/![x](y) 'title'",
		"javascript:alert(1), www.example.com and ftp://example.com without a link",
		"I met Tom [sic] at 5:30 [see above] (javascript: no!)",
		"a[i](j k), f[0] (x), [1], [x], [ ], [], ![], !, ](, [](, [a]: b c",
		"[Tom]: maybe later",
		"\\[a](javascript:x) [a\\](javascript:x) [a]\\(javascript:x) \\![a] \\<javascript:x>",
		"`[a](javascript:x)` and ``![a](b)``",
		"```md\n![a](https://example.com/1.png)\n[a](javascript:x)\n```",
		"    [a](javascript:x)\n    ![a](b)",
		"<a href=\"javascript:x\">a</a> <img src=\"https://example.com/1.png\"> <!-- ![a](b) -->",
		"<div>\n![a](b)\n</div>",
		"[a](unfinished", "![a](unfinished", "[a](javascript:x y)", "![a][b]", "< javascript:x >",
		"[an unused definition]: file:///tmp",
		"auto f = []() { return 1; }; f[0]",
		"5 < 6 > 4, x != y, *(p) = &a[0]; 100%, C:\\Users\\me, :-) <3",
		"\\", "[", "!", "[[[[[]]]]]", "\x00[\x01](https://example.com)", "&#0;&copy;&#x;",
	} {
		saved, err := tab.try(text)
		if err != nil || d.entry(tab.save.Entry).Text != text {
			t.Errorf("%q: %+v, %v", text, saved, err)
		}
	}
}

func TestStrangeTextIsCheckedInAMoment(t *testing.T) {
	d := sitDown(t)
	tab := d.newEntry()
	for _, piece := range []string{"[", "![", "[a](", "[a][", "<", "<a:", "*_", "`", "> ", "[a]: b\n", "&", "\\", "((", "]("} {
		start := time.Now()
		if _, err := tab.try(strings.Repeat(piece, 20_000/len(piece))); err != nil {
			t.Errorf("%q: %v", piece, err)
		}
		if took := time.Since(start); took > 5*time.Second {
			t.Errorf("%q took %v", piece, took)
		}
	}
}
