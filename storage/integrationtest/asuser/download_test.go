package asuser

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/supabase/supabase-go/core/configuration"
	"github.com/supabase/supabase-go/integration-testing/testkit"
	"github.com/supabase/supabase-go/storage"
	"github.com/supabase/supabase-go/storage/downloadoptions"
	"github.com/supabase/supabase-go/storage/fileoptions"
	"github.com/supabase/supabase-go/storage/integrationtest/internal/storagetest"
)

// uploadedPoster is a pseudo-random file of streamSize bytes that a signed-in user has placed in
// their own folder of the public posters bucket, with the bucket handle acting as that user, the
// file's key and the SHA-256 digest of the bytes sent, which proves a read whole.
type uploadedPoster struct {
	bucket *storage.Bucket
	key    string
	digest []byte
}

// uploadPoster signs up a user and uploads a pseudo-random stream of streamSize bytes, as
// application/octet-stream, to the user's own folder in posters, which the stack's policies allow,
// so that each download test reads back a file of its own.
func uploadPoster(t *testing.T) uploadedPoster {
	t.Helper()
	projectURL, apiKey := testkit.Credentials(t)
	user := testkit.SignUpUser(t, projectURL, apiKey)
	bucket := storagetest.NewClient(t, testkit.Credentials).
		WithAccessTokenProvider(configuration.NewAccessTokenProvider(user.AccessToken)).
		From("posters")
	key := user.ID + "/" + storagetest.UniqueName("poster") + ".bin"
	digest := sha256.New()
	stream := io.TeeReader(io.LimitReader(rand.NewChaCha8([32]byte{2}), streamSize), digest)
	if _, err := bucket.Upload(t.Context(), key, stream, fileoptions.WithContentType("application/octet-stream")); err != nil {
		t.Fatalf("Upload: %v", err)
	}
	return uploadedPoster{bucket: bucket, key: key, digest: digest.Sum(nil)}
}

// assertWhole asserts that a read of the poster, named by what, yielded streamSize bytes with the
// digest of the bytes uploaded.
func (p uploadedPoster) assertWhole(t *testing.T, what string, length int64, digest []byte) {
	t.Helper()
	if length != streamSize || !bytes.Equal(digest, p.digest) {
		t.Errorf("%s yielded %d bytes with digest %x, want %d bytes with digest %x", what, length, digest, streamSize, p.digest)
	}
}

// TestDownloadReturnsTheWholeFile reads the poster back with Download, proving the bytes arrived
// whole and carry the content type the upload set.
func TestDownloadReturnsTheWholeFile(t *testing.T) {
	poster := uploadPoster(t)
	result, err := poster.bucket.Download(t.Context(), poster.key)
	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	content := result.Bytes()
	sum := sha256.Sum256(content)
	poster.assertWhole(t, "Download", int64(len(content)), sum[:])
	if result.ContentType() != "application/octet-stream" {
		t.Errorf("ContentType() = %q, want application/octet-stream", result.ContentType())
	}
}

// TestDownloadFailsWhenTheFilePassesTheCap reads the poster with a cap one byte smaller than it,
// which fails as MaxBytesError naming the cap and the file's declared length, with no result.
func TestDownloadFailsWhenTheFilePassesTheCap(t *testing.T) {
	poster := uploadPoster(t)
	result, err := poster.bucket.Download(t.Context(), poster.key, downloadoptions.WithMaxBytes(streamSize-1))
	exceeded, ok := errors.AsType[*storage.MaxBytesError](err)
	if result != nil || !ok || exceeded.Limit != streamSize-1 || exceeded.ContentLength != streamSize {
		t.Errorf("Download = (%v, %v), want nil and a *storage.MaxBytesError with Limit %d and ContentLength %d", result, err, streamSize-1, streamSize)
	}
}

// TestDownloadStreamFailsTheReadThatPassesTheCap streams the poster under a cap one byte smaller
// than it. The body yields the bytes up to the cap and the read that would pass it fails as
// MaxBytesError naming the cap and the file's declared length.
func TestDownloadStreamFailsTheReadThatPassesTheCap(t *testing.T) {
	poster := uploadPoster(t)
	result, err := poster.bucket.DownloadStream(t.Context(), poster.key, downloadoptions.WithMaxBytes(streamSize-1))
	if err != nil {
		t.Fatalf("DownloadStream: %v", err)
	}
	read, err := io.Copy(io.Discard, result.Body())
	if closeErr := result.Body().Close(); closeErr != nil {
		t.Errorf("closing the body: %v", closeErr)
	}
	if exceeded, ok := errors.AsType[*storage.MaxBytesError](err); read != streamSize-1 || !ok || exceeded.Limit != streamSize-1 || exceeded.ContentLength != streamSize {
		t.Errorf("the body yielded %d bytes and %v, want %d bytes and a *storage.MaxBytesError with Limit %d and ContentLength %d",
			read, err, streamSize-1, streamSize-1, streamSize)
	}
}

// TestDownloadStreamReturnsTheHeadAndThenTheWholeBody streams the poster, proving the head carries
// the status, the declared length and the content type the upload set, and that the body, read
// through io.Copy, arrives whole.
func TestDownloadStreamReturnsTheHeadAndThenTheWholeBody(t *testing.T) {
	poster := uploadPoster(t)
	result, err := poster.bucket.DownloadStream(t.Context(), poster.key)
	if err != nil {
		t.Fatalf("DownloadStream: %v", err)
	}
	if result.Status() != http.StatusOK || result.ContentLength() != streamSize || result.ContentType() != "application/octet-stream" {
		t.Errorf("head = (%d, %d, %q), want (200, %d, application/octet-stream)", result.Status(), result.ContentLength(), result.ContentType(), streamSize)
	}
	sum := sha256.New()
	read, err := io.Copy(sum, result.Body())
	if err = errors.Join(err, result.Body().Close()); err != nil {
		t.Fatalf("reading the body: %v", err)
	}
	poster.assertWhole(t, "the body", read, sum.Sum(nil))
}

// TestWriteToWritesTheWholeFile streams the poster through WriteTo into a digest, proving the bytes
// written are the file whole and the count is the file's length.
func TestWriteToWritesTheWholeFile(t *testing.T) {
	poster := uploadPoster(t)
	result, err := poster.bucket.DownloadStream(t.Context(), poster.key)
	if err != nil {
		t.Fatalf("DownloadStream: %v", err)
	}
	sum := sha256.New()
	written, err := result.WriteTo(sum)
	if err != nil {
		t.Fatalf("WriteTo: %v", err)
	}
	poster.assertWhole(t, "WriteTo", written, sum.Sum(nil))
}

// TestWriteToFileAtPathWritesTheWholeFile streams the poster to a file through WriteToFileAtPath
// and reads the file back, proving it holds the file whole.
func TestWriteToFileAtPathWritesTheWholeFile(t *testing.T) {
	poster := uploadPoster(t)
	result, err := poster.bucket.DownloadStream(t.Context(), poster.key)
	if err != nil {
		t.Fatalf("DownloadStream: %v", err)
	}
	directory, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatalf("OpenRoot: %v", err)
	}
	defer func() {
		if closeErr := directory.Close(); closeErr != nil {
			t.Errorf("closing the directory: %v", closeErr)
		}
	}()
	if err = result.WriteToFileAtPath(filepath.Join(directory.Name(), "poster.bin")); err != nil {
		t.Fatalf("WriteToFileAtPath: %v", err)
	}
	content, err := directory.ReadFile("poster.bin")
	if err != nil {
		t.Fatalf("reading the file back: %v", err)
	}
	sum := sha256.Sum256(content)
	poster.assertWhole(t, "the file", int64(len(content)), sum[:])
}
