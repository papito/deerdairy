package securestore

import (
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
