package asuser

import (
	"bytes"
	"crypto/sha256"
	"io"
	"math/rand/v2"
	"net/http"
	"strings"
	"testing"

	"github.com/supabase/supabase-go/core/configuration"
	"github.com/supabase/supabase-go/integration-testing/testkit"
	"github.com/supabase/supabase-go/storage"
	"github.com/supabase/supabase-go/storage/fileoptions"
	"github.com/supabase/supabase-go/storage/integrationtest/internal/storagetest"
)

// streamSize is the size of the pseudo-random body the round trip uploads, large enough that it
// crosses the wire in many reads.
const streamSize = 4 << 20

// TestUploadAsASignedInUserRoundTrip uploads a multi-megabyte stream of unknown length to the
// user's own folder in the public posters bucket, under the stack's policies, and reads it back
// with Download, which proves the bytes arrived whole and that the key, with a space and a "?" in
// it, reached the service as given. A second upload of the key is refused as KeyAlreadyExists until
// WithUpsert replaces the file, and Update replaces it again. The content type and cache control an
// option sets come back on the download, and a file uploaded with neither comes back with the types
// the service records today, application/octet-stream and no-cache, which the service may change.
// The refused upload sends a few bytes, which the connection's buffers hold whole before the
// service answers, so the refusal is read rather than a broken write.
func TestUploadAsASignedInUserRoundTrip(t *testing.T) {
	ctx := t.Context()
	projectURL, apiKey := testkit.Credentials(t)
	user := testkit.SignUpUser(t, projectURL, apiKey)
	posters := storagetest.NewClient(t, testkit.Credentials).
		WithAccessTokenProvider(configuration.NewAccessTokenProvider(user.AccessToken)).
		From("posters")
	key := user.ID + "/" + storagetest.UniqueName("report") + " what? Q1.bin"

	digest := sha256.New()
	stream := io.TeeReader(io.LimitReader(rand.NewChaCha8([32]byte{1}), streamSize), digest)
	uploaded, err := posters.Upload(ctx, key, stream)
	if err != nil {
		t.Fatalf("Upload: %v", err)
	}
	if uploaded.FullPath() != "posters/"+key || uploaded.ID() == "" {
		t.Errorf("Upload returned full path %q and id %q, want %q and an id", uploaded.FullPath(), uploaded.ID(), "posters/"+key)
	}
	wantDigest := digest.Sum(nil)
	stored := download(t, posters, key)
	body, header := stored.Bytes(), stored.Header()
	if sum := sha256.Sum256(body); len(body) != streamSize || !bytes.Equal(sum[:], wantDigest) {
		t.Errorf("Download returned %d bytes with digest %x, want %d bytes with digest %x", len(body), sum, streamSize, wantDigest)
	}
	if header.Get("Content-Type") != "application/octet-stream" || header.Get("Cache-Control") != "no-cache" {
		t.Errorf("Download returned Content-Type %q and Cache-Control %q, want the service's defaults", header.Get("Content-Type"), header.Get("Cache-Control"))
	}

	refused, err := posters.Upload(ctx, key, strings.NewReader("second"))
	storagetest.AssertServerError(t, refused, err, http.StatusBadRequest, http.StatusConflict, "KeyAlreadyExists")

	_, err = posters.Upload(ctx, key, strings.NewReader("second"), fileoptions.WithUpsert(),
		fileoptions.WithContentType("text/plain"), fileoptions.WithCacheControl("max-age=60"))
	if err != nil {
		t.Fatalf("Upload with upsert: %v", err)
	}
	stored = download(t, posters, key)
	body, header = stored.Bytes(), stored.Header()
	if string(body) != "second" || header.Get("Content-Type") != "text/plain" || header.Get("Cache-Control") != "max-age=60" {
		t.Errorf("after the upsert Download returned %q with Content-Type %q and Cache-Control %q, want second as text/plain with max-age=60",
			body, header.Get("Content-Type"), header.Get("Cache-Control"))
	}

	updated, err := posters.Update(ctx, key, strings.NewReader("third"), fileoptions.WithContentType("text/csv"))
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.FullPath() != "posters/"+key {
		t.Errorf("Update returned full path %q, want %q", updated.FullPath(), "posters/"+key)
	}
	stored = download(t, posters, key)
	body, header = stored.Bytes(), stored.Header()
	if string(body) != "third" || header.Get("Content-Type") != "text/csv" {
		t.Errorf("after the update Download returned %q with Content-Type %q, want third as text/csv", body, header.Get("Content-Type"))
	}
}

// TestUploadOutsideThePolicyIsAccessDenied records what the stack's policies refuse, a signed-in
// user writing outside their own folder and the anonymous client writing anywhere, each answered
// AccessDenied before the body is read. The body is a few bytes so that the refusal is read rather
// than a broken write.
func TestUploadOutsideThePolicyIsAccessDenied(t *testing.T) {
	projectURL, apiKey := testkit.Credentials(t)
	anonymous := storagetest.NewClient(t, testkit.Credentials)
	user := testkit.SignUpUser(t, projectURL, apiKey)
	signedIn := anonymous.WithAccessTokenProvider(configuration.NewAccessTokenProvider(user.AccessToken))

	clients := map[string]*storage.Client{"anonymous": anonymous, "signed-in user": signedIn}
	for name, client := range clients {
		t.Run(name, func(t *testing.T) {
			key := "someone-else/" + storagetest.UniqueName("report")

			result, err := client.From("posters").Upload(t.Context(), key, strings.NewReader("refused"))
			storagetest.AssertServerError(t, result, err, http.StatusBadRequest, http.StatusForbidden, "AccessDenied")
		})
	}
}
