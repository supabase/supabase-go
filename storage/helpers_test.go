package storage_test

import (
	"io"
	"net/http"
	"net/http/httptest"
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
	body          string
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
			body:          string(body),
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
