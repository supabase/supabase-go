package asproject

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/supabase/supabase-go/integration-testing/testkit"
	"github.com/supabase/supabase-go/storage/bucketsettings"
	"github.com/supabase/supabase-go/storage/fileoptions"
	"github.com/supabase/supabase-go/storage/integrationtest/internal/storagetest"
)

// TestUploadOverTheBucketLimitFailsWithEntityTooLarge creates a bucket whose limit is sixteen bytes
// and uploads seventeen, once with the length declared, which the service refuses before it reads
// the body, and once chunked, which it refuses as the limit is passed. Both answers are
// EntityTooLarge. The bodies are a few bytes so that the refusal is read rather than a broken
// write. Both uploads failing leaves the bucket empty for the delete at the end.
func TestUploadOverTheBucketLimitFailsWithEntityTooLarge(t *testing.T) {
	ctx := t.Context()
	client := storagetest.NewClient(t, testkit.SecretCredentials)
	bucketID := storagetest.UniqueName("tiny")
	if _, err := client.CreateBucket(ctx, bucketID, bucketsettings.WithFileSizeLimit(16)); err != nil {
		t.Fatalf("CreateBucket: %v", err)
	}
	defer func() {
		if _, err := client.DeleteBucket(ctx, bucketID); err != nil {
			t.Errorf("DeleteBucket: %v", err)
		}
	}()
	seventeen := make([]byte, 17)

	t.Run("a declared length", func(t *testing.T) {
		result, err := client.From(bucketID).Upload(ctx, "declared.bin", bytes.NewReader(seventeen))
		storagetest.AssertServerError(t, result, err, http.StatusBadRequest, http.StatusRequestEntityTooLarge, "EntityTooLarge")
	})
	t.Run("an undeclared length", func(t *testing.T) {
		result, err := client.From(bucketID).Upload(ctx, "chunked.bin", io.MultiReader(bytes.NewReader(seventeen)))
		storagetest.AssertServerError(t, result, err, http.StatusBadRequest, http.StatusRequestEntityTooLarge, "EntityTooLarge")
	})
}

// TestUploadOfADisallowedTypeFailsWithInvalidMimeType uploads to avatars, which the seed limits to
// image/png and image/gif, with a type outside the list and with no type at all, which the service
// reads as application/octet-stream today and refuses the same way.
func TestUploadOfADisallowedTypeFailsWithInvalidMimeType(t *testing.T) {
	avatars := storagetest.NewClient(t, testkit.SecretCredentials).From("avatars")
	testCases := map[string][]fileoptions.UploadOption{
		"text/plain":      {fileoptions.WithContentType("text/plain")},
		"no content type": nil,
	}
	for name, options := range testCases {
		t.Run(name, func(t *testing.T) {
			result, err := avatars.Upload(t.Context(), storagetest.UniqueName("refused")+".txt", strings.NewReader("refused"), options...)
			storagetest.AssertServerError(t, result, err, http.StatusBadRequest, http.StatusUnsupportedMediaType, "InvalidMimeType")
		})
	}
}

// TestUploadRefusalsCarryTheServiceCodes records the service's answers to an upload it cannot
// place. A bucket that does not exist is NoSuchBucket, and a key the service does not allow, one
// holding a "%" or an empty one, is InvalidKey. The empty key stays on the object route, since the
// trailing "/" of the path is sent, so the service names the fault.
func TestUploadRefusalsCarryTheServiceCodes(t *testing.T) {
	ctx := t.Context()
	client := storagetest.NewClient(t, testkit.SecretCredentials)

	t.Run("a bucket that does not exist", func(t *testing.T) {
		result, err := client.From(storagetest.UniqueName("no-such-bucket")).Upload(ctx, "cat.png", strings.NewReader("cat"))
		storagetest.AssertServerError(t, result, err, http.StatusBadRequest, http.StatusNotFound, "NoSuchBucket")
	})
	t.Run("a key with a percent sign", func(t *testing.T) {
		result, err := client.From("scores").Upload(ctx, "100%.png", strings.NewReader("cat"))
		storagetest.AssertServerError(t, result, err, http.StatusBadRequest, http.StatusBadRequest, "InvalidKey")
	})
	t.Run("an empty key", func(t *testing.T) {
		result, err := client.From("scores").Upload(ctx, "", strings.NewReader("cat"))
		storagetest.AssertServerError(t, result, err, http.StatusBadRequest, http.StatusBadRequest, "InvalidKey")
	})
}
