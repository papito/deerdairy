package export

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"html"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"

	"github.com/papito/deerdairy/internal/disk"
	"github.com/papito/deerdairy/internal/disk/disktest"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
	"github.com/papito/deerdairy/ui"
)

// attach adds a file to the journal. Its name in the journal is also its content, after the start of a PNG image if it is one.
func (d *desk) attach(name string, isImage bool) securestore.ID {
	d.Helper()
	content := name
	if isImage {
		content = "\x89PNG\r\n\x1a\n" + name
	}
	added, err := d.AddAttachment(d.Context(), name, "text/plain", int64(len(content)), strings.NewReader(content))
	d.must(err)
	return added.Reveal().ID
}

func (d *desk) writeWith(day journal.Date, text string, attachments ...securestore.ID) securestore.ID {
	d.Helper()
	id := securestore.NewID()
	_, err := d.Save(d.Context(), journal.Save{Entry: id, Session: id, Number: 1, Date: day, Text: securestore.Hide(&text), AddAttachments: attachments}, d.now)
	d.must(err)
	return id
}

func address(id securestore.ID) string { return "attachments/" + id.String() + ".png" }

// textOf returns a Markdown file without its header.
func (d *desk) textOf(folder, file string) string {
	d.Helper()
	_, text, found := strings.Cut(d.read(folder, file), "\n---\n\n")
	if !found {
		d.Fatalf("%s has no header", file)
	}
	return text
}

var addressInHTML = regexp.MustCompile(`<(img src|a href)="([^"]*)"`)

// view turns a Markdown file into a web page, and returns the content of the images and links as a browser would find them.
func (d *desk) view(folder, file string) (images, links []string) {
	d.Helper()
	var page bytes.Buffer
	d.must(goldmark.New(goldmark.WithExtensions(extension.GFM)).Convert([]byte(d.textOf(folder, file)), &page))
	for _, found := range addressInHTML.FindAllStringSubmatch(page.String(), -1) {
		address, err := url.Parse(html.UnescapeString(found[2]))
		d.must(err)
		if address.IsAbs() || address.RawQuery != "" || address.Fragment != "" {
			d.Errorf("%s has the address %q", file, found[2])
			continue
		}
		content := d.read(folder, filepath.Dir(file), filepath.FromSlash(address.Path))
		if found[1] == "a href" {
			links = append(links, content)
		} else {
			images = append(images, strings.TrimPrefix(content, "\x89PNG\r\n\x1a\n"))
		}
	}
	return images, links
}

func (d *desk) expect(what string, got []string, want ...string) {
	d.Helper()
	if !slices.Equal(got, want) {
		d.Errorf("%s: got %q, want %q", what, got, want)
	}
}

func TestImagesShowInAnOrdinaryViewer(t *testing.T) {
	d := sitDown(t)
	d.must(disk.PrivateFolder(d.folder))
	names := []string{
		"lake.png", "lake.png", "LAKE.PNG", "lake (2).png", "caf\u00e9.png", "cafe\u0301.png", "湖の写真.png",
		"100% #1? a=b&c;d+e.png", "%20.png", "&amp;&copy.png", "x](y) ![z](w.png", "a)b(c.png", "_a_ *b* `c` ~~d~~ <e>.png", `\[a\]'"$x$.png`,
		"two\nlines\r\n\n# here.png", "../../up.png", `C:\Users\me.png`, "https://example.com/a.png", "data:image/png,a.png", "CON.png",
		"no extension", "false.txt", ".png", " spaces . ", strings.Repeat("long", 200) + ".png", strings.Repeat("湖", 300),
	}
	var ids []securestore.ID
	var text strings.Builder
	for i, name := range names {
		ids = append(ids, d.attach(name, true))
		fmt.Fprintf(&text, "%d ![a *description*](%s \"title\")\n", i, address(ids[i]))
	}
	d.writeWith("2025-01-01", text.String())
	d.writeWith("2026-12-24", "Below", ids...)
	d.writeWith("2026-12-25", "", append(ids[:2:2], d.attach("a [list] & more.txt", false), d.attach("page.html", false))...)
	d.writeWith("2026-12-26", "```\na block that the writer did not close", ids[0])
	d.writeWith("2026-12-27", "- a list\n\n  <!-- and a comment", ids[0])
	d.writeWith("2026-12-28", "<!-- a comment that the writer did not close", ids[0])
	d.attach("in no entry.png", true)
	d.must(d.Delete(t.Context(), d.writeWith("2026-12-24", "", d.attach("deleted.png", true)), d.now))

	alike := []string{
		"10\u00b5m.png", "10\u03bcm.png", "10\u00b5m.png", "ΟΔΟΣ.png", "οδος.png", "οδοσ (2).png", "straße.png", "STRASSE.png", "\u13a0.png", "\uab70.png", "\u13a0.png", "\uab70 (2).png",
	}
	var alikeIDs []securestore.ID
	for _, name := range alike {
		alikeIDs = append(alikeIDs, d.attach(name, true))
	}
	d.writeWith("2024-01-01", "", alikeIDs...)

	folder := filepath.Join(d.folder, d.export().Folder)
	for file, want := range map[string]struct{ images, links []string }{
		"2024/2024-01-01.md": {alike, nil},
		"2025/2025-01-01.md": {names, nil},
		"2026/2026-12-24.md": {names, nil},
		"2026/2026-12-25.md": {names[:2], []string{"a [list] & more.txt", "page.html"}},
		"2026/2026-12-26.md": {names[:1], nil},
		"2026/2026-12-27.md": {names[:1], nil},
		"2026/2026-12-28.md": {names[:1], nil},
	} {
		images, links := d.view(folder, file)
		d.expect(file+" shows", images, want.images...)
		d.expect(file+" links to", links, want.links...)
	}

	files := d.files(filepath.Join(folder, "2026", "attachments"))
	disktest.CheckOnlyForUser(t, filepath.Join(folder, "2026", "attachments", "lake.png"))
	if len(files) != len(names)+2 {
		t.Errorf("%d files were exported, want each once: %q", len(files), files)
	}
	for _, want := range []string{"lake.png", "lake (2).png", "LAKE (3).PNG", "lake (2) (2).png", "no extension.png", "false.txt.png", "a [list] & more.txt", "page.html"} {
		if !slices.Contains(files, want) {
			t.Errorf("there is no %q in %q", want, files)
		}
	}
}

func TestOnlyTheAddressesOfImagesChange(t *testing.T) {
	d := sitDown(t)
	first, second := d.attach("a (1).png", true), d.attach("b.png", true)
	texts := []string{
		"![](FIRST) ![x](FIRST) ![x](SECOND)",
		"![x](<FIRST> 'FIRST') ![FIRST]( FIRST\n\"title\" )",
		"`![x](FIRST)` ![x](FIRST) \\![x\\](FIRST)\n\n    ![x](FIRST)\n\n```\n![x](FIRST)\n```\n<!-- ![x](FIRST) -->",
		"![x][1] ![1] ![1][] ![y][ 1 ]\n\n[1]: FIRST 'title'\n[1]: FIRST\n[unused]: SECOND",
		"[1]: <SECOND>\n\n> - ![x][1]\n>\n>   # ![x](FIRST) #",
		"[![x](FIRST)](https://example.com/FIRST) ![a ![b](SECOND)](FIRST)",
		"-\t![x](FIRST)\r\n\t\r\n\t- [ ] **~~![x\r\n\ty](\r\n\t FIRST)~~**\r\n",
		"\x00 é 湖 &amp; \\* ![&#33;\\]](FIRST)  \n![x](SECOND)\n===",
	}
	originals := map[string]string{}
	for i, text := range texts {
		day := journal.Date(fmt.Sprintf("2026-12-%02d", i+1))
		stored := strings.NewReplacer("FIRST", address(first), "SECOND", address(second)).Replace(text)
		// The writer may have pasted an address with escaped characters.
		if i == 0 {
			stored = strings.Replace(stored, "attachments/", "attachments&#47;", 1)
		}
		d.writeWith(day, stored)
		originals[string(day)] = stored
	}
	want := []string{
		"![](A) ![x](A) ![x](B)",
		"![x](<A> 'FIRST') ![FIRST]( A\n\"title\" )",
		"`![x](FIRST)` ![x](A) \\![x\\](FIRST)\n\n    ![x](FIRST)\n\n```\n![x](FIRST)\n```\n<!-- ![x](FIRST) -->",
		"![x][1] ![1] ![1][] ![y][ 1 ]\n\n[1]: A 'title'\n[1]: FIRST\n[unused]: SECOND",
		"[1]: <B>\n\n> - ![x][1]\n>\n>   # ![x](A) #",
		"[![x](A)](https://example.com/FIRST) ![a ![b](B)](A)",
		"-\t![x](A)\r\n\t\r\n\t- [ ] **~~![x\r\n\ty](\r\n\t A)~~**\r\n",
		"\x00 é 湖 &amp; \\* ![&#33;\\]](A)  \n![x](B)\n===",
	}
	folder := filepath.Join(d.folder, d.export().Folder)
	for i, want := range want {
		want = strings.NewReplacer("FIRST", address(first), "SECOND", address(second), "A)", "attachments/a%20%281%29.png)", "<A>", "<attachments/a%20%281%29.png>",
			": A ", ": attachments/a%20%281%29.png ", " A\n", " attachments/a%20%281%29.png\n", "B)", "attachments/b.png)", "<B>", "<attachments/b.png>").Replace(want)
		if got := d.textOf(folder, fmt.Sprintf("2026/2026-12-%02d.md", i+1)); strings.TrimSuffix(got, "\n") != strings.TrimSuffix(want, "\n") {
			t.Errorf("got\n%q\nwant\n%q", got, want)
		}
	}
	var inJSON struct {
		Entries []exported `json:"entries"`
	}
	d.must(json.Unmarshal([]byte(d.read(folder, "journal.json")), &inJSON))
	for _, e := range inJSON.Entries {
		if e.Text != originals[e.Date] {
			t.Errorf("journal.json has the text %q, want the original %q", e.Text, originals[e.Date])
		}
	}
	if got, want := fmt.Sprintf("%+v", inJSON.Entries[7].Attachments), fmt.Sprintf("[{ID:%s File:2026/attachments/a (1).png Name:a (1).png Type:image/png Size:17} {ID:%s File:2026/attachments/b.png Name:b.png Type:image/png Size:13}]", first, second); got != want {
		t.Errorf("journal.json has the attachments\n%s\nwant\n%s", got, want)
	}
}

func TestAttachmentsThatCannotBeReadAreNamed(t *testing.T) {
	d := sitDown(t)
	added := map[string]string{} // the file on disk, by the name of the attachment
	attach := func(name string, size int) securestore.ID {
		before, _ := filepath.Glob(filepath.Join(d.paths.Attachments, "*"))
		content := bytes.Repeat([]byte{'a'}, size)
		id, err := d.AddAttachment(t.Context(), name, "", int64(size), bytes.NewReader(content))
		d.must(err)
		after, _ := filepath.Glob(filepath.Join(d.paths.Attachments, "*"))
		for _, file := range after {
			if !slices.Contains(before, file) {
				added[name] = file
			}
		}
		return id.Reveal().ID
	}
	d.writeWith("2025-01-01", "", attach("good.zip", 10))
	changed, gone := attach("changed.zip", 3<<20), attach("gone.zip", 10)
	d.writeWith("2026-12-24", "![a film]("+address(changed)+")", changed, attach("fine.zip", 3<<20), gone)
	d.writeWith("2026-12-25", "text", gone)
	stored, err := os.ReadFile(added["changed.zip"])
	d.must(err)
	stored[len(stored)-1] ^= 1
	d.must(os.WriteFile(added["changed.zip"], stored, 0o600), os.Remove(added["gone.zip"]))

	exported := d.export()
	folder := filepath.Join(d.folder, exported.Folder)
	if !exported.AttachmentsMissing {
		t.Error("the caller is not told")
	}
	d.expect("the attachments", append(d.files(filepath.Join(folder, "2025", "attachments")), d.files(filepath.Join(folder, "2026", "attachments"))...), "good.zip", "fine.zip")
	if readme, want := d.read(folder, "README.txt"), ui.Text("export_readme_missing")+"- 2026/2026-12-24.md: changed.zip\n- 2026/2026-12-24.md: gone.zip\n- 2026/2026-12-25.md: gone.zip\n"; !strings.HasSuffix(readme, want) {
		t.Errorf("the README is %q, want %q at its end", readme, want)
	}
	if got, want := d.textOf(folder, "2026/2026-12-24.md"), "![a film]("+address(changed)+")\n\n---\n\n"+ui.Text("export_missing", "name", "changed.zip")+"\n\n[fine.zip](attachments/fine.zip)\n\n"+ui.Text("export_missing", "name", "gone.zip")+"\n"; got != want {
		t.Errorf("the entry is %q, want %q", got, want)
	}
	if _, header, _ := strings.Cut(d.read(folder, "2026/2026-12-24.md"), "\nattachments: "); !strings.HasPrefix(header, "[\"fine.zip\"]\n") {
		t.Errorf("the header lists %q", header)
	}
}

// stopsLater is a context that ends when it has been asked a number of times whether it has ended.
type stopsLater struct {
	context.Context
	questions int
}

var errStopped = errors.New("stopped by the test")

func (c *stopsLater) Err() error {
	if c.questions--; c.questions < 0 {
		return errStopped
	}
	return nil
}

func TestExportStopsInTheMiddleOfAnAttachment(t *testing.T) {
	d := sitDown(t)
	content := make([]byte, 5<<20)
	file, err := d.AddAttachment(t.Context(), "film.mp4", "video/mp4", int64(len(content)), bytes.NewReader(content))
	d.must(err)
	d.writeWith("2026-12-24", "", file.Reveal().ID)
	exported, err := Write(&stopsLater{t.Context(), 20}, d.Journal, journal.Range{}, d.folder, d.now)
	if exported.Folder != "" || !errors.Is(err, errStopped) {
		t.Errorf("got %+v and the error %v", exported, err)
	}
	if left := d.files(d.folder); len(left) > 0 {
		t.Errorf("%q is left", left)
	}
}
