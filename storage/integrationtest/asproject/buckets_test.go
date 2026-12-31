package asproject

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/supabase/supabase-go/integration-testing/testkit"
	"github.com/supabase/supabase-go/storage"
	"github.com/supabase/supabase-go/storage/bucketsettings"
	"github.com/supabase/supabase-go/storage/integrationtest/internal/storagetest"
)

// expectedBucket is what a test expects a bucket to read back as: its id, its visibility and the
// two optional settings, where a zero fileSizeLimit means none.
type expectedBucket struct {
	id            string
	public        bool
	fileSizeLimit int64
	mimeTypes     []string
}

// seededBuckets lists every bucket seed.sql creates.
var seededBuckets = []expectedBucket{
	{id: "avatars", fileSizeLimit: 1048576, mimeTypes: []string{"image/png", "image/gif"}},
	{id: "scores"},
	{id: "posters", public: true},
}

// assertBucket asserts that got carries expected's settings and the timestamps the service stamps.
func assertBucket(t *testing.T, got *storage.BucketInfo, expected expectedBucket) {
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
		index := slices.IndexFunc(buckets, func(candidate storage.BucketInfo) bool { return candidate.ID() == expected.id })
		if index < 0 {
			t.Errorf("bucket %q is missing from the %d listed", expected.id, len(buckets))
			continue
		}
		assertBucket(t, &buckets[index], expected)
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
			assertBucket(t, result.Info(), expected)
		})
	}
}

// TestGetBucketMissingFailsWithNoSuchBucket pins the error model against the real service. A bucket
// that does not exist answers NoSuchBucket, with the status the service means in ServiceStatus and
// the 400 it puts on the status line in HTTPStatus.
func TestGetBucketMissingFailsWithNoSuchBucket(t *testing.T) {
	bucketID := storagetest.UniqueName("no-such-bucket")
	result, err := storagetest.NewClient(t, testkit.SecretCredentials).GetBucket(t.Context(), bucketID)
	storagetest.AssertServerError(t, result, err, http.StatusBadRequest, http.StatusNotFound, "NoSuchBucket")
}

// TestBucketManagementRoundTrip takes a bucket through its life as the project. It is created with
// a size limit and an allowlist, read back, made public without disturbing the other two settings,
// relieved of its allowlist, refused deletion while it holds a file, then emptied and deleted.
func TestBucketManagementRoundTrip(t *testing.T) {
	ctx := t.Context()
	client := storagetest.NewClient(t, testkit.SecretCredentials)
	bucketID := storagetest.UniqueName("managed")

	created, err := client.CreateBucket(ctx, bucketID,
		bucketsettings.WithFileSizeLimit(1048576),
		bucketsettings.WithAllowedMIMETypes("image/png", "image/gif"))
	if err != nil {
		t.Fatalf("CreateBucket: %v", err)
	}
	if created.Name() != bucketID {
		t.Errorf("CreateBucket named the bucket %q, want %q", created.Name(), bucketID)
	}
	expected := expectedBucket{id: bucketID, fileSizeLimit: 1048576, mimeTypes: []string{"image/png", "image/gif"}}
	assertBucket(t, getBucket(t, client, bucketID), expected)

	if _, err = client.UpdateBucket(ctx, bucketID, bucketsettings.WithPublic(true)); err != nil {
		t.Fatalf("UpdateBucket to public: %v", err)
	}
	expected.public = true
	assertBucket(t, getBucket(t, client, bucketID), expected)

	if _, err = client.UpdateBucket(ctx, bucketID, bucketsettings.WithAllowedMIMETypes()); err != nil {
		t.Fatalf("UpdateBucket lifting the allowlist: %v", err)
	}
	expected.mimeTypes = nil
	assertBucket(t, getBucket(t, client, bucketID), expected)

	if _, err = client.From(bucketID).Upload(ctx, "keep.txt", strings.NewReader("fixture")); err != nil {
		t.Fatalf("Upload: %v", err)
	}
	deleted, err := client.DeleteBucket(ctx, bucketID)
	storagetest.AssertServerError(t, deleted, err, http.StatusBadRequest, http.StatusConflict, "ResourceNotEmpty")

	if _, err = client.EmptyBucket(ctx, bucketID); err != nil {
		t.Fatalf("EmptyBucket: %v", err)
	}
	deleteOnceEmptied(t, client, bucketID)
	result, err := client.GetBucket(ctx, bucketID)
	storagetest.AssertServerError(t, result, err, http.StatusBadRequest, http.StatusNotFound, "NoSuchBucket")
}

// TestCreateBucketTwiceFailsWithBucketAlreadyExists pins the duplicate's code against the real
// service, whatever settings the second creation chooses.
func TestCreateBucketTwiceFailsWithBucketAlreadyExists(t *testing.T) {
	ctx := t.Context()
	client := storagetest.NewClient(t, testkit.SecretCredentials)
	bucketID := storagetest.UniqueName("duplicate")

	if _, err := client.CreateBucket(ctx, bucketID); err != nil {
		t.Fatalf("CreateBucket: %v", err)
	}
	result, err := client.CreateBucket(ctx, bucketID, bucketsettings.WithPublic(true))
	storagetest.AssertServerError(t, result, err, http.StatusBadRequest, http.StatusConflict, "BucketAlreadyExists")
}

// TestBucketWritesCarryTheServiceCodes pins the code and both statuses the service answers each
// refusal with, as the project, for the inputs the module sends without judging them.
func TestBucketWritesCarryTheServiceCodes(t *testing.T) {
	ctx := t.Context()
	client := storagetest.NewClient(t, testkit.SecretCredentials)
	missing := storagetest.UniqueName("no-such-bucket")

	t.Run("an empty id on create", func(t *testing.T) {
		result, err := client.CreateBucket(ctx, "")
		storagetest.AssertServerError(t, result, err, http.StatusBadRequest, http.StatusBadRequest, "InvalidBucketName")
	})
	t.Run("a size limit above the project's", func(t *testing.T) {
		// Above the 50 MiB that the stack's storage.file_size_limit defaults to.
		result, err := client.CreateBucket(ctx, storagetest.UniqueName("too-large"), bucketsettings.WithFileSizeLimit(1<<30))
		storagetest.AssertServerError(t, result, err, http.StatusBadRequest, http.StatusRequestEntityTooLarge, "EntityTooLarge")
	})
	t.Run("an update choosing no setting", func(t *testing.T) {
		result, err := client.UpdateBucket(ctx, "scores")
		storagetest.AssertServerError(t, result, err, http.StatusBadRequest, http.StatusBadRequest, "InvalidRequest")
	})
	t.Run("an update of a bucket that does not exist", func(t *testing.T) {
		result, err := client.UpdateBucket(ctx, missing, bucketsettings.WithPublic(true))
		storagetest.AssertServerError(t, result, err, http.StatusBadRequest, http.StatusNotFound, "NoSuchBucket")
	})
	t.Run("emptying a bucket that does not exist", func(t *testing.T) {
		result, err := client.EmptyBucket(ctx, missing)
		storagetest.AssertServerError(t, result, err, http.StatusBadRequest, http.StatusNotFound, "NoSuchBucket")
	})
	t.Run("deleting a bucket that does not exist", func(t *testing.T) {
		result, err := client.DeleteBucket(ctx, missing)
		storagetest.AssertServerError(t, result, err, http.StatusBadRequest, http.StatusNotFound, "NoSuchBucket")
	})
}
