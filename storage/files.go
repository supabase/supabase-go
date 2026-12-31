package storage

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/supabase/supabase-go/storage/fileoptions"
	"github.com/supabase/supabase-go/storage/internal/exchange"
	"github.com/supabase/supabase-go/storage/internal/upload"
)

// From returns the [Bucket] with the given id, through which the bucket's files are written and
// read. It makes no request and checks nothing, so a bucket the service does not know, or the
// caller may not use, is only found out by a call through it.
func (c *Client) From(bucketID string) *Bucket {
	return &Bucket{client: c, bucketID: bucketID}
}

// Bucket performs the file operations of one bucket, storing a new file with [Bucket.Upload],
// replacing one with [Bucket.Update] and reading one with [Bucket.Download] or
// [Bucket.DownloadStream]. A Bucket is an immutable value, safe for concurrent use by multiple
// goroutines, and acts with the credentials of the client it came from. It holds nothing of the
// bucket's settings, which [Client.GetBucket] reports as a [BucketInfo].
//
// Each request names the bucket and the file's key in its path, the key split at every "/" and each
// segment percent-encoded, so a key is sent as given, a "?" or a "%" included. The zero value is
// not usable, so build a Bucket with [Client.From].
type Bucket struct {
	client   *Client
	bucketID string
}

// Upload stores body as the file at key in this bucket.
//
// The body is sent as it is read, through a fixed amount of memory whatever its size. The request
// declares the body's length when body is a [*bytes.Reader], [*bytes.Buffer] or [*strings.Reader]
// or when [fileoptions.WithContentLength] states it, and sends the body chunked otherwise.
//
// The options set the content type and cache control stored with the file, and
// [fileoptions.WithUpsert] has an existing file at key replaced. The request carries only what an
// option sets. The service answers a key already in use, without [fileoptions.WithUpsert], with an
// [*Error] whose Code is "KeyAlreadyExists".
//
// It returns [ErrMissingBucketID] when the bucket id is empty and [ErrDotSegment] when the bucket
// id or a segment of key is "." or "..", before any request is sent.
func (b *Bucket) Upload(ctx context.Context, key string, body io.Reader, options ...fileoptions.UploadOption) (*UploadFileResult, error) {
	stored, err := b.store(ctx, http.MethodPost, key, body, upload.Resolve(options))
	if err != nil {
		return nil, err
	}
	return &UploadFileResult{id: stored.ID, fullPath: stored.Key}, nil
}

// UploadFileResult is the service's answer to [Bucket.Upload].
type UploadFileResult struct {
	id       string
	fullPath string
}

// ID returns the id the service gave the stored file.
func (r *UploadFileResult) ID() string { return r.id }

// FullPath returns the stored file's path as the service reports it, the bucket id and the key
// joined with "/".
func (r *UploadFileResult) FullPath() string { return r.fullPath }

// Update replaces the file at key in this bucket with body, which is sent as [Bucket.Upload] sends
// one. The options set the content type and cache control stored with the file. It returns
// [ErrMissingBucketID] when the bucket id is empty and [ErrDotSegment] when the bucket id or a
// segment of key is "." or "..", before any request is sent.
func (b *Bucket) Update(ctx context.Context, key string, body io.Reader, options ...fileoptions.Option) (*UpdateFileResult, error) {
	stored, err := b.store(ctx, http.MethodPut, key, body, upload.Resolve(options))
	if err != nil {
		return nil, err
	}
	return &UpdateFileResult{id: stored.ID, fullPath: stored.Key}, nil
}

// UpdateFileResult is the service's answer to [Bucket.Update].
type UpdateFileResult struct {
	id       string
	fullPath string
}

// ID returns the id the service gave the stored file.
func (r *UpdateFileResult) ID() string { return r.id }

// FullPath returns the stored file's path as the service reports it, the bucket id and the key
// joined with "/".
func (r *UpdateFileResult) FullPath() string { return r.fullPath }

// store sends body with method to the object route of the file at key, carrying the headers and the
// declared length that parameters hold, and decodes the service's description of the file it
// stored.
func (b *Bucket) store(ctx context.Context, method, key string, body io.Reader, parameters upload.Parameters) (storedFile, error) {
	path, err := objectPath(b.bucketID, key)
	if err != nil {
		return storedFile{}, err
	}
	response, err := b.client.perform(ctx, exchange.Request{
		Method:        method,
		EscapedRoute:  "object/" + path,
		Body:          body,
		ContentLength: parameters.ContentLength,
		Header:        parameters.Header(),
	})
	if err != nil {
		return storedFile{}, err
	}
	var stored storedFile
	if err := json.Unmarshal(response, &stored); err != nil {
		return storedFile{}, fmt.Errorf("storage: decoding stored file: %w", err)
	}
	return stored, nil
}

// storedFile is the service's description of a file it stored, as the upload and update routes
// answer it. It holds the object's id and its full path, which is the bucket id and the key joined
// with "/".
type storedFile struct {
	ID  string `json:"Id"`
	Key string `json:"Key"`
}
