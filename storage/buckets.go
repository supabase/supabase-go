package storage

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/supabase/supabase-go/storage/internal/bucket"
)

// ListBuckets lists the project's buckets, in the order that the service returns them.
func (c *Client) ListBuckets(ctx context.Context) (*ListBucketsResult, error) {
	body, err := c.send(ctx, http.MethodGet, "bucket")
	if err != nil {
		return nil, err
	}
	parsed, err := bucket.ParseList(body)
	if err != nil {
		return nil, fmt.Errorf("storage: decoding bucket list: %w", err)
	}
	result := &ListBucketsResult{buckets: make([]Bucket, 0, len(parsed))}
	for _, inner := range parsed {
		result.buckets = append(result.buckets, Bucket{inner: inner})
	}
	return result, nil
}

// GetBucket fetches the bucket with the given id. It returns [ErrMissingBucketID] when bucketID is
// empty and [ErrDotSegment] when it is "." or "..", before any request is sent. The service answers
// a bucket the request's role may not see as one that does not exist, with an [*Error] whose Code
// is "NoSuchBucket".
func (c *Client) GetBucket(ctx context.Context, bucketID string) (*GetBucketResult, error) {
	segment, err := bucketSegment(bucketID)
	if err != nil {
		return nil, err
	}
	body, err := c.send(ctx, http.MethodGet, "bucket/"+segment)
	if err != nil {
		return nil, err
	}
	parsed, err := bucket.Parse(body)
	if err != nil {
		return nil, fmt.Errorf("storage: decoding bucket: %w", err)
	}
	return &GetBucketResult{bucket: &Bucket{inner: parsed}}, nil
}

// ListBucketsResult is the service's answer to [Client.ListBuckets].
type ListBucketsResult struct {
	buckets []Bucket
}

// Buckets returns the listed buckets. The result is a copy the caller may retain and modify freely.
func (r *ListBucketsResult) Buckets() []Bucket { return slices.Clone(r.buckets) }

// GetBucketResult is the service's answer to [Client.GetBucket].
type GetBucketResult struct {
	bucket *Bucket
}

// Bucket returns the fetched bucket.
func (r *GetBucketResult) Bucket() *Bucket { return r.bucket }

// Bucket is one storage bucket as the Storage service holds it. A Bucket is immutable and safe for
// concurrent use by multiple goroutines. Timestamp accessors return the zero [time.Time] when the
// service supplied no value.
type Bucket struct {
	inner bucket.Bucket
}

// ID returns the bucket's unique id, the value every bucket operation takes.
func (b *Bucket) ID() string { return b.inner.ID() }

// Name returns the bucket's name.
func (b *Bucket) Name() string { return b.inner.Name() }

// IsPublic reports whether anyone can download the bucket's files through their public URLs,
// without a token. Every other operation on a public bucket still runs under the request's role.
func (b *Bucket) IsPublic() bool { return b.inner.IsPublic() }

// FileSizeLimit returns the largest upload the bucket accepts, in bytes, reporting false when the
// bucket sets no limit of its own. The project-wide limit applies either way.
func (b *Bucket) FileSizeLimit() (int64, bool) { return b.inner.FileSizeLimit() }

// AllowedMIMETypes returns the MIME types the bucket accepts on upload, each a type such as
// image/png or a wildcard such as image/*, and empty when the bucket restricts none. The result is
// a copy the caller may retain and modify freely.
func (b *Bucket) AllowedMIMETypes() []string { return b.inner.AllowedMIMETypes() }

// CreatedAt returns when the bucket was created.
func (b *Bucket) CreatedAt() time.Time { return b.inner.CreatedAt() }

// UpdatedAt returns when the bucket's settings last changed.
func (b *Bucket) UpdatedAt() time.Time { return b.inner.UpdatedAt() }
