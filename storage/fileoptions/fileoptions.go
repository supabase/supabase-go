// Package fileoptions carries the options that the SDK's file upload and update calls take,
// expressed as functional options. They set the content type and cache control stored with the
// file, the length the request declares for its body and, for an upload alone, whether an existing
// file at the key is replaced. A request carries only what an option sets.
package fileoptions

import "github.com/supabase/supabase-go/storage/internal/upload"

// UploadOption sets one parameter of an upload. Options are applied in the order they are supplied,
// the last setting of a parameter winning.
type UploadOption interface {
	uploadOption()
}

// Option sets one parameter that an upload and an update both take.
type Option interface {
	UploadOption
	option()
}

// uploadOnly is an option that an upload alone takes.
type uploadOnly struct{ upload.Setter }

func (uploadOnly) uploadOption() {}

// either is an option that an upload and an update both take.
type either struct{ upload.Setter }

func (either) uploadOption() {}

func (either) option() {}

// WithContentType sets the Content-Type header of the request, the media type stored with the file
// and served with it, such as image/png.
func WithContentType(mediaType string) Option {
	return either{func(parameters *upload.Parameters) {
		parameters.ContentType = mediaType
	}}
}

// WithCacheControl sets the Cache-Control header of the request, the caching directives stored with
// the file and served with it, such as max-age=3600.
func WithCacheControl(directives string) Option {
	return either{func(parameters *upload.Parameters) {
		parameters.CacheControl = directives
	}}
}

// WithContentLength declares that the body yields exactly size bytes, so the request carries a
// Content-Length rather than sending the body chunked. A body that yields fewer bytes fails the
// request and one that yields more is cut off at size. A body that is a [*bytes.Reader],
// [*bytes.Buffer] or [*strings.Reader] declares its length without this option.
func WithContentLength(size int64) Option {
	return either{func(parameters *upload.Parameters) {
		parameters.ContentLength = size
	}}
}

// WithUpsert has an upload replace an existing file at the key rather than fail with the service's
// "KeyAlreadyExists".
func WithUpsert() UploadOption {
	return uploadOnly{func(parameters *upload.Parameters) {
		parameters.Upsert = true
	}}
}
