package output

import (
	"slices"
	"time"
)

// Android extension: a program with an end keeps every fragment made, so the viewer can go back in it.

// FiniteAdapter is an adapter that can keep the whole of a program with an end.
type FiniteAdapter interface {
	Adapter
	// Finite is the adapter for a program that lasts runtime.
	Finite(runtime time.Duration) Adapter
}

// Finite is f for a program that lasts runtime; one of no known length keeps f as it is.
func (f Factory) Finite(runtime time.Duration) Factory {
	if runtime <= 0 {
		return f
	}
	finite := slices.Clone(f)
	for i, adapter := range finite {
		if a, ok := adapter.(FiniteAdapter); ok {
			finite[i] = a.Finite(runtime)
		}
	}
	return finite
}
