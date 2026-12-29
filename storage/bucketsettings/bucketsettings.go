// Package bucketsettings carries the settings the SDK's bucket creation and update calls take: the
// bucket's visibility, the size limit it puts on an upload and the MIME types it accepts, expressed
// as functional options. A setting no option chooses is left out of the request, so a creation
// takes the service's default for it and an update leaves its stored value as it is.
package bucketsettings

import (
	"slices"

	"github.com/supabase/supabase-go/storage/internal/settings"
)

// Option sets one bucket setting. Options are applied in the order they are supplied, the last
// setting of a parameter winning.
type Option interface {
	option()
}

// setting is the one concrete Option, applied through the setter it embeds.
type setting struct{ settings.Setter }

func (setting) option() {}

// WithPublic sets whether anyone can download the bucket's files through their public URLs, without
// a token. Every other operation on a public bucket still runs under the request's role.
func WithPublic(public bool) Option {
	return setting{func(parameters *settings.Parameters) {
		parameters.Public = &public
	}}
}

// WithFileSizeLimit caps the size of a file uploaded to the bucket, in bytes. The project-wide
// limit applies either way.
func WithFileSizeLimit(limit int64) Option {
	return setting{func(parameters *settings.Parameters) {
		parameters.FileSizeLimit = &limit
	}}
}

// WithAllowedMIMETypes restricts uploads to the given MIME types, each a type such as image/png or
// a wildcard such as image/*. A call with no arguments removes the restriction.
func WithAllowedMIMETypes(mimeTypes ...string) Option {
	return setting{func(parameters *settings.Parameters) {
		var allowed []string
		if len(mimeTypes) > 0 {
			allowed = slices.Clone(mimeTypes)
		}
		parameters.AllowedMIMETypes = &allowed
	}}
}
