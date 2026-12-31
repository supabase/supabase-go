package storage_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"sync"
	"testing"

	"github.com/supabase/supabase-go/storage"
)

// testAPIKey is the project key every test client holds, which the tests assert travels on the
// apikey header.
const testAPIKey = "TEST_API_KEY"

// endUserJWT stands in for a signed-in user's access token.
const endUserJWT = "END_USER_JWT"

// recordedRequest is what the stand-in Storage service saw of one request.
type recordedRequest struct {
	method        string
	escapedPath   string
	apiKey        string
	authorization string
	contentType   string
	cacheControl  string
	upsert        string
	body          string
	contentLength int64
}

// mockStorageServer stands in for the Storage service, answering every request with one scripted
// status and body and recording what each request carried.
type mockStorageServer struct {
	server *httptest.Server
	status int
	body   string

	mutex    sync.Mutex
	received []recordedRequest
}

// newMockStorageServer starts a server answering every request with status and body.
func newMockStorageServer(t *testing.T, status int, body string) *mockStorageServer {
	t.Helper()
	mock := &mockStorageServer{status: status, body: body}
	mock.server = httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body, err := io.ReadAll(request.Body)
		if err != nil {
			t.Errorf("reading the request body: %v", err)
		}
		mock.record(recordedRequest{
			method:        request.Method,
			escapedPath:   request.URL.EscapedPath(),
			apiKey:        request.Header.Get("apikey"),
			authorization: request.Header.Get("Authorization"),
			contentType:   request.Header.Get("Content-Type"),
			cacheControl:  request.Header.Get("Cache-Control"),
			upsert:        request.Header.Get("x-upsert"),
			body:          string(body),
			contentLength: request.ContentLength,
		})
		writer.WriteHeader(mock.status)
		if _, err := writer.Write([]byte(mock.body)); err != nil {
			t.Errorf("writing the response body: %v", err)
		}
	}))
	t.Cleanup(mock.server.Close)
	return mock
}

// record appends one received request. The server calls it from its own goroutine.
func (m *mockStorageServer) record(seen recordedRequest) {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	m.received = append(m.received, seen)
}

// requests returns the requests the server has received so far, in order.
func (m *mockStorageServer) requests() []recordedRequest {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	return slices.Clone(m.received)
}

// client builds a storage client wired to the mock server, holding testAPIKey.
func (m *mockStorageServer) client(t *testing.T) *storage.Client {
	t.Helper()
	client, err := storage.New(m.server.URL, testAPIKey)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return client
}

// roundTripperFunc is an http.RoundTripper standing in for the network, so a test can inspect the
// request the module built before any of it is sent.
type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

// countingReader counts the reads made on the reader it wraps.
type countingReader struct {
	io.Reader
	reads int
}

func (r *countingReader) Read(p []byte) (int, error) {
	r.reads++
	return r.Reader.Read(p)
}

// clientFor starts a stand-in Storage service that answers every request through handler and
// returns a storage client wired to it, holding testAPIKey, for the tests that script how an answer
// arrives rather than what it says.
func clientFor(t *testing.T, handler http.HandlerFunc) *storage.Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, err := storage.New(server.URL, testAPIKey)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return client
}

// openTemporaryDirectory opens a new temporary directory as an [os.Root], which is closed when the
// test ends.
func openTemporaryDirectory(t *testing.T) *os.Root {
	t.Helper()
	directory, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatalf("OpenRoot: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := directory.Close(); closeErr != nil {
			t.Errorf("closing the directory: %v", closeErr)
		}
	})
	return directory
}
