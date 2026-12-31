package asuser

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// fetchPublic reads the file at key in the public bucket bucketID through its public URL, the route
// the service serves without a policy, and returns the body and the response headers. The tests use
// it to read back what they uploaded. Each segment of the key is escaped as a path segment, which
// is how the service expects it.
func fetchPublic(t *testing.T, projectURL, apiKey, bucketID, key string) ([]byte, http.Header) {
	t.Helper()
	segments := strings.Split(key, "/")
	for i, segment := range segments {
		segments[i] = url.PathEscape(segment)
	}
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet,
		projectURL+"/storage/v1/object/public/"+bucketID+"/"+strings.Join(segments, "/"), nil)
	if err != nil {
		t.Fatalf("building the public URL request for %s/%s: %v", bucketID, key, err)
	}
	request.Header.Set("apikey", apiKey)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("fetching %s/%s: %v", bucketID, key, err)
	}
	body, err := io.ReadAll(response.Body)
	if err = errors.Join(err, response.Body.Close()); err != nil {
		t.Fatalf("reading %s/%s: %v", bucketID, key, err)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("fetching %s/%s: HTTP %d: %s", bucketID, key, response.StatusCode, body)
	}
	return body, response.Header
}
