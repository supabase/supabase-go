package asproject

import (
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/supabase/supabase-go/integration-testing/testkit"
	"github.com/supabase/supabase-go/storage"
	"github.com/supabase/supabase-go/storage/integrationtest/internal/storagetest"
)

// seededBucket is one bucket that integration-testing/supabase/seed.sql creates, with the settings
// the tests expect to read back. A zero fileSizeLimit means the row sets none.
type seededBucket struct {
	id            string
	public        bool
	fileSizeLimit int64
	mimeTypes     []string
}

// seededBuckets lists every bucket seed.sql creates.
var seededBuckets = []seededBucket{
	{id: "avatars", fileSizeLimit: 1048576, mimeTypes: []string{"image/png", "image/gif"}},
	{id: "scores"},
	{id: "posters", public: true},
}

// assertSeeded asserts that got carries expected's settings and the timestamps the service stamps.
func assertSeeded(t *testing.T, got *storage.Bucket, expected seededBucket) {
	t.Helper()
	if got.ID() != expected.id || got.Name() != expected.id {
		t.Errorf("ID and Name = (%q, %q), want both %q", got.ID(), got.Name(), expected.id)
	}
	if got.IsPublic() != expected.public {
		t.Errorf("IsPublic = %t, want %t", got.IsPublic(), expected.public)
	}
	limit, limited := got.FileSizeLimit()
	if wantLimited := expected.fileSizeLimit != 0; limit != expected.fileSizeLimit || limited != wantLimited {
		t.Errorf("FileSizeLimit = (%d, %t), want (%d, %t)", limit, limited, expected.fileSizeLimit, wantLimited)
	}
	if !slices.Equal(got.AllowedMIMETypes(), expected.mimeTypes) {
		t.Errorf("AllowedMIMETypes = %q, want %q", got.AllowedMIMETypes(), expected.mimeTypes)
	}
	if got.CreatedAt().IsZero() || got.UpdatedAt().IsZero() {
		t.Errorf("CreatedAt and UpdatedAt = (%v, %v), want both set", got.CreatedAt(), got.UpdatedAt())
	}
}

// TestListBucketsReturnsTheSeededBuckets pins the project's view of the bucket list. Every bucket
// seed.sql created is there, with its settings and the service's timestamps decoded.
func TestListBucketsReturnsTheSeededBuckets(t *testing.T) {
	result, err := storagetest.NewClient(t, testkit.SecretCredentials).ListBuckets(t.Context())
	if err != nil {
		t.Fatalf("ListBuckets: %v", err)
	}
	buckets := result.Buckets()
	for _, expected := range seededBuckets {
		index := slices.IndexFunc(buckets, func(candidate storage.Bucket) bool { return candidate.ID() == expected.id })
		if index < 0 {
			t.Errorf("bucket %q is missing from the %d listed", expected.id, len(buckets))
			continue
		}
		assertSeeded(t, &buckets[index], expected)
	}
}

// TestGetBucketReturnsEachSeededBucket fetches each seeded bucket on its own and reads every
// accessor back.
func TestGetBucketReturnsEachSeededBucket(t *testing.T) {
	client := storagetest.NewClient(t, testkit.SecretCredentials)
	for _, expected := range seededBuckets {
		t.Run(expected.id, func(t *testing.T) {
			result, err := client.GetBucket(t.Context(), expected.id)
			if err != nil {
				t.Fatalf("GetBucket: %v", err)
			}
			assertSeeded(t, result.Bucket(), expected)
		})
	}
}

// TestGetBucketMissingFailsWithNoSuchBucket pins the error model against the real service. A bucket
// that does not exist answers NoSuchBucket, with the status the service means in ServiceStatus and
// the 400 it puts on the status line in HTTPStatus.
func TestGetBucketMissingFailsWithNoSuchBucket(t *testing.T) {
	bucketID := fmt.Sprintf("no-such-bucket-%d", time.Now().UnixNano())
	result, err := storagetest.NewClient(t, testkit.SecretCredentials).GetBucket(t.Context(), bucketID)
	storagetest.AssertServerError(t, result, err, http.StatusBadRequest, http.StatusNotFound, "NoSuchBucket")
}
