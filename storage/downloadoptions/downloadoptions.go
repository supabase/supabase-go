// Package downloadoptions carries the options that the SDK's file downloads take, buffered and
// streamed alike, expressed as functional options. They cap the bytes the body yields, and a
// download with no option yields the whole body.
package downloadoptions

import "github.com/supabase/supabase-go/storage/internal/download"

// Option sets one parameter of a download. Options are applied in the order they are supplied, the
// last setting of a parameter winning.
type Option interface {
	option()
}

// setting is the one concrete Option, applied through the setter it embeds.
type setting struct{ download.Setter }

func (setting) option() {}

// WithMaxBytes caps the bytes a download yields at limit, counted as they arrive and never taken
// from the Content-Length header. A buffered download fails as soon as a byte beyond limit arrives,
// with the connection closed there and nothing of the body kept, and a streamed download's body
// fails the read that would pass limit, handing out nothing beyond it. A negative limit counts as
// zero.
func WithMaxBytes(limit int64) Option {
	limit = max(limit, 0)
	return setting{func(parameters *download.Parameters) {
		parameters.MaxBytes = &limit
	}}
}
