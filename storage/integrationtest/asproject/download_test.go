package asproject

import (
	"net/http"
	"strings"
	"testing"

	"github.com/supabase/supabase-go/core/configuration"
	"github.com/supabase/supabase-go/integration-testing/testkit"
	"github.com/supabase/supabase-go/storage/integrationtest/internal/storagetest"
)

// TestDownloadRefusalsCarryTheServiceCodes records the service's answers to a download it will not
// serve a signed-in user, from both calls and before any body is handed over. A key that does not
// exist in the user's own folder is NoSuchKey. A file in a private bucket the user has no policy on
// is NoSuchKey too, since Row Level Security hides the row rather than refusing the read, and that
// file is planted with the secret key, whose role bypasses the policies, so that the answer is the
// policy's and not the file's absence. A bucket that does not exist is NoSuchBucket.
func TestDownloadRefusalsCarryTheServiceCodes(t *testing.T) {
	ctx := t.Context()
	projectURL, apiKey := testkit.Credentials(t)
	user := testkit.SignUpUser(t, projectURL, apiKey)
	client := storagetest.NewClient(t, testkit.Credentials).
		WithAccessTokenProvider(configuration.NewAccessTokenProvider(user.AccessToken))
	planted := storagetest.UniqueName("private") + ".txt"
	if _, err := storagetest.NewClient(t, testkit.SecretCredentials).From("scores").Upload(ctx, planted, strings.NewReader("private")); err != nil {
		t.Fatalf("Upload as the project: %v", err)
	}

	testCases := []struct {
		name, bucketID, key, code string
	}{
		{"a key that does not exist", "posters", user.ID + "/" + storagetest.UniqueName("missing"), "NoSuchKey"},
		{"a file the user has no policy on", "scores", planted, "NoSuchKey"},
		{"a bucket that does not exist", storagetest.UniqueName("no-such-bucket"), "cat.png", "NoSuchBucket"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			bucket := client.From(testCase.bucketID)
			collected, err := bucket.Download(ctx, testCase.key)
			storagetest.AssertServerError(t, collected, err, http.StatusBadRequest, http.StatusNotFound, testCase.code)
			streamed, err := bucket.DownloadStream(ctx, testCase.key)
			storagetest.AssertServerError(t, streamed, err, http.StatusBadRequest, http.StatusNotFound, testCase.code)
		})
	}
}
