package storage

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/supabase/supabase-go/storage/bucketsettings"
	"github.com/supabase/supabase-go/storage/internal/bucket"
	"github.com/supabase/supabase-go/storage/internal/settings"
)

// ListBuckets lists the project's buckets, in the order that the service returns them.
func (c *Client) ListBuckets(ctx context.Context) (*ListBucketsResult, error) {
	body, err := c.send(ctx, http.MethodGet, "bucket", nil)
	if err != nil {
		return nil, err
	}
	parsed, err := bucket.ParseList(body)
	if err != nil {
		return nil, fmt.Errorf("storage: decoding bucket list: %w", err)
	}
	result := &ListBucketsResult{buckets: make([]BucketInfo, 0, len(parsed))}
	for _, inner := range parsed {
		result.buckets = append(result.buckets, BucketInfo{inner: inner})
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
	body, err := c.send(ctx, http.MethodGet, "bucket/"+segment, nil)
	if err != nil {
		return nil, err
	}
	parsed, err := bucket.Parse(body)
	if err != nil {
		return nil, fmt.Errorf("storage: decoding bucket: %w", err)
	}
	return &GetBucketResult{info: &BucketInfo{inner: parsed}}, nil
}

// ListBucketsResult is the service's answer to [Client.ListBuckets].
type ListBucketsResult struct {
	buckets []BucketInfo
}

// Buckets returns the listed buckets. The result is a copy the caller may retain and modify freely.
func (r *ListBucketsResult) Buckets() []BucketInfo { return slices.Clone(r.buckets) }

// GetBucketResult is the service's answer to [Client.GetBucket].
type GetBucketResult struct {
	info *BucketInfo
}

// Info returns the fetched bucket's description.
func (r *GetBucketResult) Info() *BucketInfo { return r.info }

// BucketInfo describes one storage bucket as the Storage service holds it, the answer to
// [Client.GetBucket] and each entry of [Client.ListBuckets]. A BucketInfo is immutable and safe for
// concurrent use by multiple goroutines. Timestamp accessors return the zero [time.Time] when the
// service supplied no value.
type BucketInfo struct {
	inner bucket.Bucket
}

// ID returns the bucket's unique id, the value every bucket operation takes.
func (b *BucketInfo) ID() string { return b.inner.ID() }

// Name returns the bucket's name.
func (b *BucketInfo) Name() string { return b.inner.Name() }

// IsPublic reports whether anyone can download the bucket's files through their public URLs,
// without a token. Every other operation on a public bucket still runs under the request's role.
func (b *BucketInfo) IsPublic() bool { return b.inner.IsPublic() }

// FileSizeLimit returns the largest upload the bucket accepts, in bytes, reporting false when the
// bucket sets no limit of its own. The project-wide limit applies either way.
func (b *BucketInfo) FileSizeLimit() (int64, bool) { return b.inner.FileSizeLimit() }

// AllowedMIMETypes returns the MIME types the bucket accepts on upload, each a type such as
// image/png or a wildcard such as image/*, and empty when the bucket restricts none. The result is
// a copy the caller may retain and modify freely.
func (b *BucketInfo) AllowedMIMETypes() []string { return b.inner.AllowedMIMETypes() }

// CreatedAt returns when the bucket was created.
func (b *BucketInfo) CreatedAt() time.Time { return b.inner.CreatedAt() }

// UpdatedAt returns the time the service reports as the bucket's last update.
func (b *BucketInfo) UpdatedAt() time.Time { return b.inner.UpdatedAt() }

// CreateBucket creates a bucket with the given id, which is also its name, applying the settings
// the options choose. A setting no option chooses takes the service's default. The service answers
// an id already in use with an [*Error] whose Code is "BucketAlreadyExists".
func (c *Client) CreateBucket(ctx context.Context, bucketID string, options ...bucketsettings.Option) (*CreateBucketResult, error) {
	payload := createBucketPayload{ID: bucketID, Name: bucketID, Parameters: settings.Resolve(options)}
	body, err := c.send(ctx, http.MethodPost, "bucket", payload)
	if err != nil {
		return nil, err
	}
	var created createdBucket
	if err := json.Unmarshal(body, &created); err != nil {
		return nil, fmt.Errorf("storage: decoding created bucket: %w", err)
	}
	return &CreateBucketResult{name: created.Name}, nil
}

// CreateBucketResult is the service's answer to [Client.CreateBucket].
type CreateBucketResult struct {
	name string
}

// Name returns the name of the bucket the service created.
func (r *CreateBucketResult) Name() string { return r.name }

// UpdateBucket changes the settings the options choose on the bucket with the given id, leaving its
// other settings as they are. It returns [ErrMissingBucketID] when bucketID is empty and
// [ErrDotSegment] when it is "." or "..", before any request is sent. The service answers a bucket
// the request's role may not change as one that does not exist, with an [*Error] whose Code is
// "NoSuchBucket".
func (c *Client) UpdateBucket(ctx context.Context, bucketID string, options ...bucketsettings.Option) (*UpdateBucketResult, error) {
	segment, err := bucketSegment(bucketID)
	if err != nil {
		return nil, err
	}
	if _, err := c.send(ctx, http.MethodPut, "bucket/"+segment, settings.Resolve(options)); err != nil {
		return nil, err
	}
	return &UpdateBucketResult{}, nil
}

// UpdateBucketResult is the service's answer to [Client.UpdateBucket]. The wire success carries
// only a confirmation message, so the result carries nothing.
type UpdateBucketResult struct{}

// EmptyBucket removes every file in the bucket with the given id, leaving the bucket itself. The
// service may complete the removal after it has answered. It returns [ErrMissingBucketID] when
// bucketID is empty and [ErrDotSegment] when it is "." or "..", before any request is sent. A
// bucket that does not exist fails with an [*Error] whose Code is "NoSuchBucket".
func (c *Client) EmptyBucket(ctx context.Context, bucketID string) (*EmptyBucketResult, error) {
	segment, err := bucketSegment(bucketID)
	if err != nil {
		return nil, err
	}
	if _, err := c.send(ctx, http.MethodPost, "bucket/"+segment+"/empty", nil); err != nil {
		return nil, err
	}
	return &EmptyBucketResult{}, nil
}

// EmptyBucketResult is the service's answer to [Client.EmptyBucket]. The wire success carries only
// a confirmation message, so the result carries nothing.
type EmptyBucketResult struct{}

// DeleteBucket deletes the bucket with the given id. A bucket that still holds files is refused
// with an [*Error] whose Code is "ResourceNotEmpty", and [Client.EmptyBucket] removes them. It
// returns [ErrMissingBucketID] when bucketID is empty and [ErrDotSegment] when it is "." or "..",
// before any request is sent. The service answers a bucket the request's role may not delete as one
// that does not exist, with an [*Error] whose Code is "NoSuchBucket".
func (c *Client) DeleteBucket(ctx context.Context, bucketID string) (*DeleteBucketResult, error) {
	segment, err := bucketSegment(bucketID)
	if err != nil {
		return nil, err
	}
	if _, err := c.send(ctx, http.MethodDelete, "bucket/"+segment, nil); err != nil {
		return nil, err
	}
	return &DeleteBucketResult{}, nil
}

// DeleteBucketResult is the service's answer to [Client.DeleteBucket]. The wire success carries
// only a confirmation message, so the result carries nothing.
type DeleteBucketResult struct{}

// createBucketPayload is the body of a bucket creation: the id, which is also the name, and the
// settings the options chose.
type createBucketPayload struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	settings.Parameters
}

// createdBucket is the service's answer to a bucket creation, naming the bucket it stored.
type createdBucket struct {
	Name string `json:"name"`
}
