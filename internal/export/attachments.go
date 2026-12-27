package export

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"

	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
	"github.com/papito/deerdairy/ui"
)

const attachmentsFolder = "attachments"

type attachment struct {
	ID   securestore.ID `json:"id"`
	File string         `json:"file,omitzero"` // empty if the attachment could not be read
	Name string         `json:"name,omitzero"`
	Type string         `json:"type,omitzero"`
	Size int64          `json:"size,omitzero"`
}

func (w *writer) copyAttachment(ctx context.Context, year string, a journal.Attachment) (attachment, error) {
	y := w.years[year]
	if copied, found := y.attachments[a.ID]; found {
		return copied, nil
	}
	copied := attachment{ID: a.ID, Name: a.Name, Type: a.Type, Size: a.Size}
	file, err := w.journal.OpenAttachment(a.ID)
	unreadable := err
	if err == nil {
		defer func() { _ = file.Close() }()
		folder := filepath.Join(w.folder, year, attachmentsFolder)
		if err := os.MkdirAll(folder, 0o700); err != nil {
			return copied, err
		}
		to, err := y.attachmentNames.create(folder, nameWithExtension(a))
		if err != nil {
			return copied, err
		}
		if unreadable, err = copyFile(ctx, to, file); err != nil {
			return copied, err
		}
		copied.File = year + "/" + attachmentsFolder + "/" + filepath.Base(to.Name())
	} else if !errors.Is(err, securestore.ErrNotFound) && !errors.Is(err, securestore.ErrDamaged) && !errors.Is(err, securestore.ErrFileUnreadable) {
		return copied, err
	}
	if unreadable != nil {
		copied.File = ""
		slog.Info("an attachment is missing from the export", "error", unreadable)
	}
	y.attachments[a.ID] = copied
	return copied, nil
}

// copyFile closes the new file. If the original is unreadable, it removes the new file and returns the reason.
func copyFile(ctx context.Context, to *os.File, original io.Reader) (unreadable, _ error) {
	_, err := io.Copy(to, readerFunc(func(p []byte) (int, error) {
		if err := context.Cause(ctx); err != nil {
			return 0, err
		}
		n, err := original.Read(p)
		if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, securestore.ErrClosed) {
			unreadable = err
		}
		return n, err
	}))
	if unreadable != nil {
		return unreadable, errors.Join(to.Close(), os.Remove(to.Name()))
	}
	return nil, errors.Join(err, to.Close())
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

var imageExtensions = []string{".jpg", ".jpeg", ".png", ".gif", ".webp", ".avif", ".heic", ".heif"}

// nameWithExtension helps programs that show an image only if its file name has the extension of an image.
func nameWithExtension(a journal.Attachment) string {
	name := SafeName(a.Name)
	if _, extension := splitName(name); a.Image && !slices.Contains(imageExtensions, strings.ToLower(extension)) {
		name += "." + strings.Replace(strings.TrimPrefix(a.Type, "image/"), "jpeg", "jpg", 1)
	}
	return name
}

var markdownSymbols = regexp.MustCompile("[\\\\`*_~&\\[\\]]")

func escapeMarkdown(name string) string { return markdownSymbols.ReplaceAllString(name, `\$0`) }

func withAttachments(e entry) string {
	addresses := make(map[securestore.ID]string)
	for _, a := range e.Attachments {
		if a.File != "" {
			addresses[a.ID] = attachmentsFolder + "/" + EncodeName(path.Base(a.File))
		}
	}
	content, shown := e.Text, make(map[securestore.ID]bool)
	if len(e.Attachments) > 0 {
		content = journal.ReplaceImageAddresses(content, func(id securestore.ID) string {
			shown[id] = true
			return addresses[id]
		})
	}
	var others []string
	for _, a := range e.Attachments {
		link := "[" + escapeMarkdown(path.Base(a.File)) + "](" + addresses[a.ID] + ")"
		switch {
		case a.File == "":
			others = append(others, ui.Text("export_missing", "name", escapeMarkdown(a.shownName())))
		case shown[a.ID]:
		case journal.IsImage(a.Type):
			others = append(others, "!"+link)
		default:
			others = append(others, link)
		}
	}
	if content != "" && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	if len(others) == 0 {
		return content
	}
	added := strings.Join(others, "\n\n") + "\n"
	if swallowsWhatFollows(content) {
		return added + "\n---\n\n" + content
	}
	return content + "\n---\n\n" + added
}

func (a attachment) shownName() string {
	if a.Name == "" {
		return ui.Text("file_damaged")
	}
	return SafeName(a.Name)
}

// swallowsWhatFollows tells whether a text ends with a code block or HTML that is not closed.
func swallowsWhatFollows(markdown string) bool {
	document := goldmark.DefaultParser().Parse(text.NewReader([]byte(markdown + "\n.")))
	return document.LastChild().Kind() != ast.KindParagraph
}
