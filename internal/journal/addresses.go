package journal

import (
	"strings"

	"github.com/yuin/goldmark/ast"
	source "github.com/yuin/goldmark/text"

	"github.com/papito/deerdairy/internal/securestore"
)

// AddressError means that a text was not saved because it has an image, or a link that is not allowed. The page removes these
// itself, so this happens only if it has missed one.
type AddressError struct {
	Address securestore.Hidden[string]
	IsImage bool
}

func (*AddressError) Error() string { return "the text has an image, or a link that is not allowed" }

// checkAddresses reads the text as Markdown, because only that shows what is a link and what is not.
func checkAddresses(text string) error {
	data := []byte(text)
	return ast.Walk(markdown.Parser().Parse(source.NewReader(data)), func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		var address string
		switch n := n.(type) {
		case *ast.Image:
			return ast.WalkStop, &AddressError{securestore.Hide(unescape(n.Destination)), true}
		case *ast.Link:
			address = unescape(n.Destination)
		case *ast.AutoLink:
			if n.AutoLinkType == ast.AutoLinkURL {
				address = string(n.URL(data))
			}
		}
		if entering && address != "" && !isAllowed(address) {
			return ast.WalkStop, &AddressError{Address: securestore.Hide(address)}
		}
		return ast.WalkContinue, nil
	})
}

// isAllowed finds the scheme as a browser does: it ignores control characters and spaces at the start, and tabs and line ends
// anywhere.
func isAllowed(address string) bool {
	address = strings.TrimLeftFunc(address, func(r rune) bool { return r <= ' ' })
	scheme, _, found := strings.Cut(strings.NewReplacer("\t", "", "\n", "", "\r", "").Replace(address), ":")
	switch strings.ToLower(scheme) {
	case "http", "https", "mailto":
		return found
	}
	return false
}
