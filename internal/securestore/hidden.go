package securestore

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"log/slog"
)

// hidden keeps a value out of printed text. The value is inside a function because fmt does not call
// Format on unexported fields. It prints what is inside them, and for a function that is only an address.
type hidden[T any] struct{ value func() T }

func hide[T any](value T) hidden[T] {
	return hidden[T]{func() T { return value }}
}

func (hidden[T]) Format(state fmt.State, _ rune) {
	_, _ = fmt.Fprint(state, "[hidden]")
}

func (hidden[T]) LogValue() slog.Value {
	return slog.StringValue("[hidden]")
}

// Hidden is for the content and secrets of other packages. It prints as "[hidden]", and only Reveal shows the value. The
// types of this package do not use it, because Reveal would then show their values too.
type Hidden[T any] struct{ hidden[T] }

func Hide[T any](value T) Hidden[T] { return Hidden[T]{hide(value)} }

// Reveal returns the zero value of T if nothing was hidden.
func (h Hidden[T]) Reveal() (value T) {
	if h.value != nil {
		value = h.value()
	}
	return value
}

// UnmarshalJSONFrom hides a value as soon as it is read.
func (h *Hidden[T]) UnmarshalJSONFrom(decoder *jsontext.Decoder) error {
	var value T
	err := json.UnmarshalDecode(decoder, &value)
	*h = Hide(value)
	return err
}
