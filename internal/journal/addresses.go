package journal

import (
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/yuin/goldmark/ast"
	source "github.com/yuin/goldmark/text"

	"github.com/papito/deerdairy/internal/securestore"
)

// AddressError means that a text was not saved because it has a link that is not allowed, or an image that is not an attachment. The
// page removes most of these itself.
type AddressError struct {
	Address securestore.Hidden[string]
	IsImage bool
}

func (*AddressError) Error() string { return "the text has an image or a link that is not allowed" }

var imageAddress = regexp.MustCompile(`^attachments/([0-9a-f]{32})\.[0-9a-z]+$`)

func attachmentIn(address string) (id securestore.ID, found bool) {
	parts := imageAddress.FindStringSubmatch(address)
	if parts == nil {
		return id, false
	}
	id, err := securestore.ParseID(parts[1])
	return id, err == nil
}

// checkAddresses reads the text as Markdown, because only that shows what is a link or an image and what is not. It returns the
// attachments that the text shows as images, which may not exist.
func checkAddresses(text string) (shown []securestore.ID, _ error) {
	data := []byte(text)
	err := ast.Walk(markdown.Parser().Parse(source.NewReader(data)), func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		var address string
		switch n := n.(type) {
		case *ast.Image:
			if !entering {
				break
			}
			image := unescape(n.Destination)
			id, found := attachmentIn(image)
			if !found {
				return ast.WalkStop, &AddressError{securestore.Hide(image), true}
			}
			shown = append(shown, id)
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
	return shown, err
}

// ReplaceImageAddresses gives the images in a text new addresses, and changes nothing else. It calls newAddress with the attachment of
// each image. An image stays as it is if the answer is empty.
func ReplaceImageAddresses(text string, newAddress func(securestore.ID) string) string {
	data := []byte(text)
	type place struct{ start, end int }
	replacements := make(map[place]string) // several images can share one address
	_ = ast.Walk(markdown.Parser().Parse(source.NewReader(data)), func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		image, isImage := n.(*ast.Image)
		if !isImage || !entering {
			return ast.WalkContinue, nil
		}
		if id, found := attachmentIn(unescape(image.Destination)); found {
			// goldmark does not tell where a destination is, but returns it as a slice of data.
			start := cap(data) - cap(image.Destination)
			if address := newAddress(id); address != "" {
				replacements[place{start, start + len(image.Destination)}] = address
			}
		}
		return ast.WalkContinue, nil
	})
	var replaced strings.Builder
	end := 0
	for _, p := range slices.SortedFunc(maps.Keys(replacements), func(a, b place) int { return a.start - b.start }) {
		replaced.WriteString(text[end:p.start] + replacements[p])
		end = p.end
	}
	return replaced.String() + text[end:]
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
