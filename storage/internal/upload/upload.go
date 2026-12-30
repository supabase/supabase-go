// Package upload resolves the options of the file upload and update calls into the [Parameters]
// they set, which become the headers and the declared length of either request. The option types of
// package fileoptions embed a [Setter], through which [Resolve] applies them.
package upload

import (
	"net/http"

	"github.com/supabase/supabase-go/storage/internal/options"
)

// Parameters holds what a call's options set. ContentType and CacheControl are header values, each
// empty until an option sets it and absent from [Parameters.Header] while empty. ContentLength is
// the length the request declares for its body, zero to declare none. Upsert is whether an existing
// file at the key is replaced.
type Parameters struct {
	ContentType   string
	CacheControl  string
	ContentLength int64
	Upsert        bool
}

// Setter sets one parameter.
type Setter = options.Setter[Parameters]

// Resolve applies options, in the order they are supplied, to an empty Parameters and returns the
// result. A nil option sets nothing.
func Resolve[O any](supplied []O) Parameters { return options.Resolve[Parameters](supplied) }

// Header returns the headers that the set parameters become. Content-Type and Cache-Control carry
// the values set, and x-upsert is "true" when Upsert is set. A parameter that is not set has no
// header.
func (p Parameters) Header() http.Header {
	header := http.Header{}
	if p.ContentType != "" {
		header.Set("Content-Type", p.ContentType)
	}
	if p.CacheControl != "" {
		header.Set("Cache-Control", p.CacheControl)
	}
	if p.Upsert {
		header.Set("x-upsert", "true")
	}
	return header
}
