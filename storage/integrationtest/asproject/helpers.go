package asproject

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/supabase/supabase-go/integration-testing/testkit"
	"github.com/supabase/supabase-go/storage"
)

// emptyingWait bounds how long deleteOnceEmptied waits for the removal EmptyBucket queued to
// finish, and emptyingPoll is the pause between its attempts. The local stack runs the service's
// queue inline, so there the first attempt succeeds and neither runs.
const (
	emptyingWait = 30 * time.Second
	emptyingPoll = 500 * time.Millisecond
)

// deleteOnceEmptied deletes the bucket with the given id, retrying while the service still refuses
// the deletion as ResourceNotEmpty, since EmptyBucket answers before the removal it queued is
// complete. It fails the test on any other error, and once emptyingWait has passed with the bucket
// still refused.
func deleteOnceEmptied(t *testing.T, client *storage.Client, bucketID string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), emptyingWait)
	defer cancel()
	for {
		_, err := client.DeleteBucket(ctx, bucketID)
		if err == nil {
			return
		}
		if serverError, ok := errors.AsType[*storage.Error](err); !ok || serverError.Code != "ResourceNotEmpty" {
			t.Fatalf("DeleteBucket after EmptyBucket: %v", err)
		}
		select {
		case <-ctx.Done():
			t.Fatalf("DeleteBucket still refused as ResourceNotEmpty %v after EmptyBucket", emptyingWait)
		case <-time.After(emptyingPoll):
		}
	}
}

// getBucket fetches the bucket with the given id, failing the test when the fetch fails.
func getBucket(t *testing.T, client *storage.Client, bucketID string) *storage.BucketInfo {
	t.Helper()
	result, err := client.GetBucket(t.Context(), bucketID)
	if err != nil {
		t.Fatalf("GetBucket %s: %v", bucketID, err)
	}
	return result.Info()
}

// uploadObject stores a small text file under key in the bucket through the storage service's
// object route, as the project, so that a test has a file to empty from the bucket. The request
// carries the secret key on the apikey header.
func uploadObject(t *testing.T, bucketID, key string) {
	t.Helper()
	projectURL, apiKey := testkit.SecretCredentials(t)
	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost,
		projectURL+"/storage/v1/object/"+bucketID+"/"+key, strings.NewReader("fixture"))
	if err != nil {
		t.Fatalf("building the upload request for %s/%s: %v", bucketID, key, err)
	}
	request.Header.Set("apikey", apiKey)
	request.Header.Set("Content-Type", "text/plain")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("uploading %s/%s: %v", bucketID, key, err)
	}
	body, err := io.ReadAll(response.Body)
	if err = errors.Join(err, response.Body.Close()); err != nil {
		t.Fatalf("reading the upload response for %s/%s: %v", bucketID, key, err)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("uploading %s/%s: HTTP %d: %s", bucketID, key, response.StatusCode, body)
	}
}
