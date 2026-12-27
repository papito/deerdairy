package journal

import (
	"bufio"
	"bytes"
	"html"
	"iter"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	renderer "github.com/yuin/goldmark/renderer/html"
	source "github.com/yuin/goldmark/text"
)

var markdown = goldmark.New(goldmark.WithExtensions(extension.Strikethrough, extension.TaskList))

const longestFirstLine = 300 // characters

// firstLine returns the text of the first Markdown block that has any, on one line and without Markdown symbols.
func firstLine(text string) (line string) {
	for block, isDescription := range shownText(text) {
		if isDescription {
			continue
		}
		if line = onOneLine(block); line != "" {
			break
		}
	}
	return firstCharacters(line, longestFirstLine)
}

func firstCharacters(text string, most int) string {
	characters := 0
	for at := range text {
		if characters++; characters > most {
			return text[:at]
		}
	}
	return text
}

func onOneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

// shownText returns what a reader sees of a Markdown text, without Markdown symbols: the text of each block, followed by the
// descriptions of the images in it.
func shownText(text string) iter.Seq2[string, bool] {
	return func(yield func(shown string, isDescription bool) bool) {
		data := []byte(text)
		_ = ast.Walk(markdown.Parser().Parse(source.NewReader(data)), func(n ast.Node, entering bool) (ast.WalkStatus, error) {
			_, isImage := n.(*ast.Image)
			if !entering || n.Type() == ast.TypeInline && !isImage {
				return ast.WalkContinue, nil
			}
			var shown []byte
			switch n := n.(type) {
			case *ast.CodeBlock, *ast.FencedCodeBlock:
				shown = n.Lines().Value(data)
			case *ast.HTMLBlock:
				shown = n.Lines().Value(data)
				if n.HasClosure() {
					shown = append(shown, n.ClosureLine.Value(data)...)
				}
			default:
				shown = inlineText(n, data)
			}
			if len(shown) > 0 && !yield(string(shown), isImage) {
				return ast.WalkStop, nil
			}
			return ast.WalkContinue, nil
		})
	}
}

// inlineText returns the text that is directly in a node, and not in a block or an image inside it.
func inlineText(node ast.Node, data []byte) []byte {
	var text bytes.Buffer
	_ = ast.Walk(node, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		if _, isImage := n.(*ast.Image); n != node && (isImage || n.Type() != ast.TypeInline) {
			return ast.WalkSkipChildren, nil
		}
		switch n := n.(type) {
		case *ast.AutoLink:
			text.Write(n.Label(data))
		case *ast.RawHTML:
			text.Write(n.Segments.Value(data))
		case *ast.Text:
			if n.IsRaw() || n.Parent().Kind() == ast.KindCodeSpan {
				text.Write(n.Value(data))
			} else {
				text.WriteString(unescape(n.Value(data)))
			}
			if n.SoftLineBreak() || n.HardLineBreak() {
				text.WriteByte(' ')
			}
		}
		return ast.WalkContinue, nil
	})
	return text.Bytes()
}

// unescape turns \* into * and &amp; into &. goldmark can only turn them into HTML, so that is undone afterwards.
func unescape(text []byte) string {
	var written bytes.Buffer
	buffer := bufio.NewWriter(&written)
	renderer.DefaultWriter.Write(buffer, text)
	_ = buffer.Flush()
	return html.UnescapeString(written.String())
}
