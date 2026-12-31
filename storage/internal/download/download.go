// Package download resolves the options of a file download into the [Parameters] they set. The
// option type of package downloadoptions embeds a [Setter], through which [Resolve] applies it.
package download

import "github.com/supabase/supabase-go/storage/internal/options"

// Parameters holds what a call's options set. MaxBytes is the cap on the bytes the body yields, nil
// for no cap.
type Parameters struct {
	MaxBytes *int64
}

// Setter sets one parameter.
type Setter = options.Setter[Parameters]

// Resolve applies options, in the order they are supplied, to an empty Parameters and returns the
// result. A nil option sets nothing.
func Resolve[O any](supplied []O) Parameters { return options.Resolve[Parameters](supplied) }
