package journal

import (
	"bufio"
	"bytes"
	"html"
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
	data := []byte(text)
	_ = ast.Walk(markdown.Parser().Parse(source.NewReader(data)), func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering || n.Type() == ast.TypeInline {
			return ast.WalkContinue, nil
		}
		var block []byte
		switch n.Kind() {
		case ast.KindCodeBlock, ast.KindFencedCodeBlock, ast.KindHTMLBlock:
			block = n.Lines().Value(data)
		default:
			block = inlineText(n, data)
		}
		if line = strings.Join(strings.Fields(string(block)), " "); line != "" {
			return ast.WalkStop, nil
		}
		return ast.WalkContinue, nil
	})
	if characters := []rune(line); len(characters) > longestFirstLine {
		line = string(characters[:longestFirstLine])
	}
	return line
}

// inlineText returns the text that is directly in a block, and not in a block inside it.
func inlineText(block ast.Node, data []byte) []byte {
	var text bytes.Buffer
	_ = ast.Walk(block, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		if n != block && n.Type() != ast.TypeInline {
			return ast.WalkSkipChildren, nil
		}
		switch n := n.(type) {
		case *ast.Image:
			return ast.WalkSkipChildren, nil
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
