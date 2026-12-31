// Package bucket owns the Storage service's bucket resource. [Parse] and [ParseList] decode the
// service's bucket JSON and the opaque [Bucket] values hold the result, readable only through
// accessors so no code outside this package can express a mutation of their contents. The defensive
// copy lives here, next to the state it protects.
package bucket

import (
	"encoding/json"
	"slices"
	"time"
)

// Bucket is the opaque state of one bucket. Timestamp accessors return the zero [time.Time] when
// the service supplied no value.
type Bucket struct {
	id               string
	name             string
	public           bool
	fileSizeLimit    int64
	hasFileSizeLimit bool
	allowedMIMETypes []string
	createdAt        time.Time
	updatedAt        time.Time
}

// ID returns the bucket's unique id.
func (b Bucket) ID() string { return b.id }

// Name returns the bucket's name.
func (b Bucket) Name() string { return b.name }

// IsPublic reports whether the bucket's files are downloadable through their public URLs.
func (b Bucket) IsPublic() bool { return b.public }

// FileSizeLimit returns the largest upload the bucket accepts, in bytes, reporting false when the
// bucket sets no limit of its own.
func (b Bucket) FileSizeLimit() (int64, bool) { return b.fileSizeLimit, b.hasFileSizeLimit }

// AllowedMIMETypes returns the MIME types the bucket accepts on upload, empty when it restricts
// none. The result is a copy the caller may retain and modify freely.
func (b Bucket) AllowedMIMETypes() []string { return slices.Clone(b.allowedMIMETypes) }

// CreatedAt returns when the bucket was created.
func (b Bucket) CreatedAt() time.Time { return b.createdAt }

// UpdatedAt returns the time the service reports as the bucket's last update.
func (b Bucket) UpdatedAt() time.Time { return b.updatedAt }

// wire is one bucket as the service serves it, holding the fields this package decodes.
type wire struct {
	ID               string     `json:"id"`
	Name             string     `json:"name"`
	Public           bool       `json:"public"`
	FileSizeLimit    *int64     `json:"file_size_limit"`
	AllowedMIMETypes []string   `json:"allowed_mime_types"`
	CreatedAt        *time.Time `json:"created_at"`
	UpdatedAt        *time.Time `json:"updated_at"`
}

// Parse decodes the JSON object of one bucket.
func Parse(body []byte) (Bucket, error) {
	var decoded wire
	if err := json.Unmarshal(body, &decoded); err != nil {
		return Bucket{}, err
	}
	return fromWire(decoded), nil
}

// ParseList decodes a JSON array of buckets, in the service's order.
func ParseList(body []byte) ([]Bucket, error) {
	var decoded []wire
	if err := json.Unmarshal(body, &decoded); err != nil {
		return nil, err
	}
	buckets := make([]Bucket, 0, len(decoded))
	for _, item := range decoded {
		buckets = append(buckets, fromWire(item))
	}
	return buckets, nil
}

// fromWire builds a Bucket from its decoded wire form, where an absent file_size_limit reports no
// limit and an absent timestamp is the zero time.
func fromWire(decoded wire) Bucket {
	parsed := Bucket{
		id:               decoded.ID,
		name:             decoded.Name,
		public:           decoded.Public,
		allowedMIMETypes: decoded.AllowedMIMETypes,
		createdAt:        timeOrZero(decoded.CreatedAt),
		updatedAt:        timeOrZero(decoded.UpdatedAt),
	}
	if decoded.FileSizeLimit != nil {
		parsed.fileSizeLimit, parsed.hasFileSizeLimit = *decoded.FileSizeLimit, true
	}
	return parsed
}

// timeOrZero dereferences an optional wire timestamp, yielding the zero time when the field was
// absent.
func timeOrZero(value *time.Time) time.Time {
	if value == nil {
		return time.Time{}
	}
	return *value
}
