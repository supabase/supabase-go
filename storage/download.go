package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"

	"github.com/supabase/supabase-go/storage/downloadoptions"
	"github.com/supabase/supabase-go/storage/internal/download"
	"github.com/supabase/supabase-go/storage/internal/exchange"
)

// Download reads the file at key in this bucket into memory and returns it once the whole body has
// arrived.
//
// With [downloadoptions.WithMaxBytes] the body is collected up to that cap, counted as the bytes
// arrive, and a body that holds more fails with [*MaxBytesError], the connection closed there and
// nothing kept. Without the option the whole body is collected, whatever its size.
//
// The service answers a file that does not exist, or that the request's role may not see, with an
// [*Error] whose Code is "NoSuchKey". A failure while the body arrives, such as a dropped
// connection, is the transport's error, wrapped, and never an [*Error].
//
// It returns [ErrMissingBucketID] when the bucket id is empty and [ErrDotSegment] when the bucket
// id or a segment of key is "." or "..", before any request is sent.
func (b *Bucket) Download(ctx context.Context, key string, options ...downloadoptions.Option) (*DownloadFileResult, error) {
	stream, err := b.DownloadStream(ctx, key, options...)
	if err != nil {
		return nil, err
	}
	collected, err := collect(stream.body)
	if err != nil {
		return nil, err
	}
	return &DownloadFileResult{header: stream.header, bytes: collected}, nil
}

// DownloadFileResult is the service's answer to [Bucket.Download], the file's content and the
// header map it was served with.
type DownloadFileResult struct {
	header http.Header
	bytes  []byte
}

// Bytes returns the file's content. The result is a copy the caller may retain and modify freely.
func (r *DownloadFileResult) Bytes() []byte { return slices.Clone(r.bytes) }

// ContentType returns the Content-Type header the file was served with, empty when there was none.
func (r *DownloadFileResult) ContentType() string { return r.header.Get("Content-Type") }

// Header returns the header map the file was served with. The result is a copy the caller may
// retain and modify freely.
func (r *DownloadFileResult) Header() http.Header { return r.header.Clone() }

// DownloadStream opens the file at key in this bucket and returns as soon as the response head has
// arrived, with the status, the header map and the body still to be read from the service, so a
// file of any size is read through a fixed amount of memory.
//
// The body is read once, through [DownloadStreamResult.Body], [DownloadStreamResult.WriteTo] or
// [DownloadStreamResult.WriteToFileAtPath]. With [downloadoptions.WithMaxBytes] the body is capped,
// counted as the bytes are read, and the read that would pass the cap fails with [*MaxBytesError],
// handing out nothing beyond it. Without the option the body is the whole file.
//
// A non-2xx answer is returned as an [*Error] from this call, before any body is handed over, and
// the service answers a file that does not exist, or that the request's role may not see, with the
// Code "NoSuchKey".
//
// It returns [ErrMissingBucketID] when the bucket id is empty and [ErrDotSegment] when the bucket
// id or a segment of key is "." or "..", before any request is sent.
func (b *Bucket) DownloadStream(ctx context.Context, key string, options ...downloadoptions.Option) (*DownloadStreamResult, error) {
	path, err := objectPath(b.bucketID, key)
	if err != nil {
		return nil, err
	}
	parameters := download.Resolve(options)
	response, err := b.client.open(ctx, exchange.Request{Method: http.MethodGet, EscapedRoute: "object/" + path})
	if err != nil {
		return nil, err
	}
	body := response.Body
	if parameters.MaxBytes != nil {
		body = &cappedBody{
			ReadCloser:    response.Body,
			limit:         *parameters.MaxBytes,
			remaining:     *parameters.MaxBytes,
			contentLength: response.ContentLength,
		}
	}
	return &DownloadStreamResult{
		status:        response.StatusCode,
		header:        response.Header,
		contentLength: response.ContentLength,
		body:          body,
	}, nil
}

// DownloadStreamResult is the service's answer to [Bucket.DownloadStream], the response head and
// the body still to be read. The head does not change once the result is returned. The body is one
// stream, read by a single goroutine, which the result hands over once, to the caller through
// [DownloadStreamResult.Body] or to [DownloadStreamResult.WriteTo], on which
// [DownloadStreamResult.WriteToFileAtPath] is built.
type DownloadStreamResult struct {
	status        int
	header        http.Header
	contentLength int64
	body          io.ReadCloser
	taken         atomic.Bool
}

// Status returns the response's HTTP status code.
func (r *DownloadStreamResult) Status() int { return r.status }

// Header returns the response's header map. The result is a copy the caller may retain and modify
// freely.
func (r *DownloadStreamResult) Header() http.Header { return r.header.Clone() }

// ContentType returns the Content-Type header the file is served with, empty when there is none.
func (r *DownloadStreamResult) ContentType() string { return r.header.Get("Content-Type") }

// ContentLength returns the number of bytes the body yields, as the response declares it, or -1
// when that is unknown, as when the response declares no length or the transport decodes a
// compressed body on the way through.
func (r *DownloadStreamResult) ContentLength() int64 { return r.contentLength }

// Body returns the body, which the caller reads once and closes. Calling it hands the body over, so
// a [DownloadStreamResult.WriteTo] or [DownloadStreamResult.WriteToFileAtPath] that follows returns
// [ErrBodyConsumed], and calling it again returns the same body. After either of those it returns
// the body they closed, whose reads fail. Closing the body before its end closes the connection. A
// failure while it is read, such as a dropped connection or a body shorter than its declared
// length, is reported by the read as the transport's error, never as an [*Error], and under a cap
// the read that would pass it fails with [*MaxBytesError].
func (r *DownloadStreamResult) Body() io.ReadCloser {
	r.taken.Store(true)
	return r.body
}

// WriteTo writes the body to w, reading the body to its end and closing it, and returns the number
// of bytes written, implementing [io.WriterTo].
//
// It takes the body whether it succeeds or fails, so a download is written once. A second call, or
// a call after [DownloadStreamResult.Body] has handed the body over, returns [ErrBodyConsumed]
// before anything is written, as do all but one of any calls made at once. A failed write is
// retried with a new [Bucket.DownloadStream].
//
// A failure is returned wrapped, so [errors.Is] and [errors.As] reach it, a [*MaxBytesError] under
// a cap included, and the count then holds the bytes written to w before it, which may be part of
// the body.
func (r *DownloadStreamResult) WriteTo(w io.Writer) (written int64, err error) {
	if !r.taken.CompareAndSwap(false, true) {
		return 0, ErrBodyConsumed
	}
	defer func() {
		if closeErr := r.body.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	if written, err = io.Copy(w, r.body); err != nil {
		return written, bodyError("storage: writing body", err)
	}
	return written, nil
}

// WriteToFileAtPath writes the body to the file at path through [DownloadStreamResult.WriteTo],
// replacing the file in one step once the whole body has arrived.
//
// The bytes go to a new temporary file in the same directory, which is flushed to the disk and
// renamed over path once the whole body has arrived, so path holds either what it held before or
// the whole body and never part of one. On any failure the temporary file is removed and path is
// left as it was, and the failure is returned wrapped, so [errors.Is] and [errors.As] reach it, a
// [*MaxBytesError] under a cap and the [ErrBodyConsumed] of a body already handed over included.
// The directory must exist and is not created. A destination beside which no file can be created,
// such as a named pipe or a device, is written through WriteTo instead.
//
// The file is created readable and writable by its owner alone, as [os.CreateTemp] creates it, and
// a file already at path is replaced, its mode not kept.
func (r *DownloadStreamResult) WriteToFileAtPath(path string) error {
	if r.taken.Load() {
		return ErrBodyConsumed
	}
	temporary, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.partial")
	if err != nil {
		return fmt.Errorf("storage: creating temporary file: %w", err)
	}
	if err := r.fill(temporary); err != nil {
		return errors.Join(err, os.Remove(temporary.Name()))
	}
	if err := os.Rename(temporary.Name(), path); err != nil {
		return errors.Join(fmt.Errorf("storage: replacing file: %w", err), os.Remove(temporary.Name()))
	}
	return nil
}

// fill writes the body through WriteTo into file, flushes file to the disk and closes it, so that
// the bytes are stored before anything names them. file is closed whatever the outcome, and a
// failure is returned wrapped.
func (r *DownloadStreamResult) fill(file *os.File) error {
	if _, err := r.WriteTo(file); err != nil {
		return errors.Join(err, file.Close())
	}
	if err := file.Sync(); err != nil {
		return errors.Join(fmt.Errorf("storage: flushing file: %w", err), file.Close())
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("storage: closing file: %w", err)
	}
	return nil
}

// collect reads body to its end and closes it, returning what it held and nothing on a failure of
// the read, which bodyError shapes. Closing a body whose read failed under the cap drops the
// connection rather than draining it.
func collect(body io.ReadCloser) (collected []byte, err error) {
	defer func() {
		if closeErr := body.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	if collected, err = io.ReadAll(body); err != nil {
		return nil, bodyError("storage: reading response body", err)
	}
	return collected, nil
}

// bodyError returns a failure of a read of the body wrapped with prefix, since it is the
// transport's, unless it is the body's own [*MaxBytesError], which is returned as it is.
func bodyError(prefix string, err error) error {
	if _, isCap := errors.AsType[*MaxBytesError](err); isCap {
		return err
	}
	return fmt.Errorf("%s: %w", prefix, err)
}

// cappedBody is a response body under a cap. It hands out bytes up to the cap and fails the read
// that would pass it with [*MaxBytesError], handing out nothing beyond, so a body of exactly the
// cap is read in full and a longer one is found out on the read that passes it. It asks the body
// for at most one byte beyond what remains of the cap, which is how the two are told apart with no
// arithmetic that a cap of math.MaxInt64 could overflow. It carries the length the response
// declared into the error, since the caller of a buffered download has no other way to it.
type cappedBody struct {
	io.ReadCloser
	limit         int64
	remaining     int64
	contentLength int64
	exceeded      bool
}

func (c *cappedBody) Read(p []byte) (int, error) {
	if c.exceeded {
		return 0, c.failure()
	}
	if c.remaining < int64(len(p)) {
		p = p[:c.remaining+1]
	}
	n, err := c.ReadCloser.Read(p)
	if int64(n) <= c.remaining {
		c.remaining -= int64(n)
		return n, err
	}
	c.exceeded = true
	n = int(c.remaining)
	c.remaining = 0
	return n, c.failure()
}

// failure is the error every read reports once the cap is passed, naming the cap and the length the
// response declared.
func (c *cappedBody) failure() *MaxBytesError {
	return &MaxBytesError{Limit: c.limit, ContentLength: c.contentLength}
}
