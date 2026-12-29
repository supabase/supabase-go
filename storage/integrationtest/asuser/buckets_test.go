package asuser

import (
	"net/http"
	"testing"

	"github.com/supabase/supabase-go/core/configuration"
	"github.com/supabase/supabase-go/integration-testing/testkit"
	"github.com/supabase/supabase-go/storage"
	"github.com/supabase/supabase-go/storage/bucketsettings"
	"github.com/supabase/supabase-go/storage/integrationtest/internal/storagetest"
)

// TestBucketsWithoutAPolicyAreInvisible pins the boundary a program holding the publishable key
// meets. The stack grants the anon and authenticated roles no policy on storage.buckets, so the
// list is empty and a seeded bucket reads as one that does not exist, for the anonymous client and
// for a signed-in user alike. The user's answer is NoSuchBucket rather than AccessDenied, which is
// what the service answers a token it rejects, so the test also proves that the bearer token
// reached the service and was accepted.
func TestBucketsWithoutAPolicyAreInvisible(t *testing.T) {
	projectURL, apiKey := testkit.Credentials(t)
	anonymous := storagetest.NewClient(t, testkit.Credentials)
	user := testkit.SignUpUser(t, projectURL, apiKey)
	signedIn := anonymous.WithAccessTokenProvider(configuration.NewAccessTokenProvider(user.AccessToken))

	clients := map[string]*storage.Client{"anonymous": anonymous, "signed-in user": signedIn}
	for name, client := range clients {
		t.Run(name, func(t *testing.T) {
			listed, err := client.ListBuckets(t.Context())
			if err != nil {
				t.Fatalf("ListBuckets: %v", err)
			}
			if buckets := listed.Buckets(); len(buckets) != 0 {
				t.Errorf("ListBuckets returned %d buckets, want none", len(buckets))
			}
			result, err := client.GetBucket(t.Context(), "scores")
			storagetest.AssertServerError(t, result, err, http.StatusBadRequest, http.StatusNotFound, "NoSuchBucket")
		})
	}
}

// TestBucketManagementWithoutAPolicyIsRefused pins what a program holding the publishable key
// cannot do to buckets, for the anonymous client and for a signed-in user alike, since the stack
// grants their roles no policy on storage.buckets. A creation is refused by Row Level Security as
// AccessDenied. An update and a deletion answer NoSuchBucket, as a read does, because the policy
// hides the row rather than refusing the statement. Emptying is refused as AccessDenied with the
// 403 on the status line as well as in the body, whatever the policies say, because the service
// accepts that call from the service role alone.
func TestBucketManagementWithoutAPolicyIsRefused(t *testing.T) {
	projectURL, apiKey := testkit.Credentials(t)
	anonymous := storagetest.NewClient(t, testkit.Credentials)
	user := testkit.SignUpUser(t, projectURL, apiKey)
	signedIn := anonymous.WithAccessTokenProvider(configuration.NewAccessTokenProvider(user.AccessToken))

	clients := map[string]*storage.Client{"anonymous": anonymous, "signed-in user": signedIn}
	for name, client := range clients {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			bucketID := storagetest.UniqueBucketID("refused")

			created, err := client.CreateBucket(ctx, bucketID)
			storagetest.AssertServerError(t, created, err, http.StatusBadRequest, http.StatusForbidden, "AccessDenied")

			updated, err := client.UpdateBucket(ctx, "scores", bucketsettings.WithPublic(true))
			storagetest.AssertServerError(t, updated, err, http.StatusBadRequest, http.StatusNotFound, "NoSuchBucket")

			emptied, err := client.EmptyBucket(ctx, "scores")
			storagetest.AssertServerError(t, emptied, err, http.StatusForbidden, http.StatusForbidden, "AccessDenied")

			deleted, err := client.DeleteBucket(ctx, "scores")
			storagetest.AssertServerError(t, deleted, err, http.StatusBadRequest, http.StatusNotFound, "NoSuchBucket")
		})
	}
}
