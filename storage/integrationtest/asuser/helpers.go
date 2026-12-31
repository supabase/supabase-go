package asuser

import (
	"testing"

	"github.com/supabase/supabase-go/storage"
)

// download reads the file at key through bucket into memory, failing the test when the read fails.
func download(t *testing.T, bucket *storage.Bucket, key string) *storage.DownloadFileResult {
	t.Helper()
	result, err := bucket.Download(t.Context(), key)
	if err != nil {
		t.Fatalf("Download %s: %v", key, err)
	}
	return result
}
