package storage_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/supabase/supabase-go/core/configuration"
	"github.com/supabase/supabase-go/core/responses"
	"github.com/supabase/supabase-go/storage"
)

// TestNewValidationPropagates pins that New reports the configuration sentinels for an unusable
// project URL or key, and returns no client.
func TestNewValidationPropagates(t *testing.T) {
	testCases := []struct {
		name       string
		projectURL string
		key        string
		want       error
	}{
		{name: "missing URL", key: testAPIKey, want: configuration.ErrMissingURL},
		{name: "missing key", projectURL: "https://PROJECT_ID.supabase.co", want: configuration.ErrMissingKey},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			client, err := storage.New(testCase.projectURL, testCase.key)
			if client != nil || !errors.Is(err, testCase.want) {
				t.Errorf("New = (%v, %v), want (nil, %v)", client, err, testCase.want)
			}
		})
	}
}

// avatarsBody is one bucket as the service serves it, setting a size limit and the MIME types it
// accepts and stamping its times with a +00:00 offset.
const avatarsBody = `{"id":"avatars","name":"avatars","owner":"","public":false,"type":"STANDARD",
	"file_size_limit":1048576,"allowed_mime_types":["image/png","image/gif"],
	"created_at":"2026-12-01T09:30:00.123456+00:00","updated_at":"2026-12-02T10:15:00+00:00"}`

// postersBody is one bucket as the service serves it, setting neither a size limit nor MIME types
// and stamping its times with Z.
const postersBody = `{"id":"posters","name":"posters","owner":"","public":true,"type":"STANDARD",
	"file_size_limit":null,"allowed_mime_types":null,
	"created_at":"2026-12-03T08:00:00.000001Z","updated_at":"2026-12-03T08:00:00.000001Z"}`

// listBody is the service's list of the buckets avatarsBody and postersBody describe.
const listBody = "[" + avatarsBody + "," + postersBody + "]"

// expectedBucket is what a test expects each accessor of a bucket to report.
type expectedBucket struct {
	id        string
	public    bool
	limit     int64
	limited   bool
	mimeTypes []string
	createdAt time.Time
	updatedAt time.Time
}

// expectedAvatars and expectedPosters are what avatarsBody and postersBody decode to.
var (
	expectedAvatars = expectedBucket{
		id:        "avatars",
		limit:     1048576,
		limited:   true,
		mimeTypes: []string{"image/png", "image/gif"},
		createdAt: time.Date(2026, time.December, 1, 9, 30, 0, 123456000, time.UTC),
		updatedAt: time.Date(2026, time.December, 2, 10, 15, 0, 0, time.UTC),
	}
	expectedPosters = expectedBucket{
		id:        "posters",
		public:    true,
		createdAt: time.Date(2026, time.December, 3, 8, 0, 0, 1000, time.UTC),
		updatedAt: time.Date(2026, time.December, 3, 8, 0, 0, 1000, time.UTC),
	}
)

// assertBucket asserts that every accessor of got reports what want expects.
func assertBucket(t *testing.T, got *storage.BucketInfo, want expectedBucket) {
	t.Helper()
	if got.ID() != want.id || got.Name() != want.id {
		t.Errorf("ID and Name = (%q, %q), want both %q", got.ID(), got.Name(), want.id)
	}
	if got.IsPublic() != want.public {
		t.Errorf("IsPublic = %t, want %t", got.IsPublic(), want.public)
	}
	if limit, limited := got.FileSizeLimit(); limit != want.limit || limited != want.limited {
		t.Errorf("FileSizeLimit = (%d, %t), want (%d, %t)", limit, limited, want.limit, want.limited)
	}
	if mimeTypes := got.AllowedMIMETypes(); !slices.Equal(mimeTypes, want.mimeTypes) {
		t.Errorf("AllowedMIMETypes = %q, want %q", mimeTypes, want.mimeTypes)
	}
	if !got.CreatedAt().Equal(want.createdAt) || !got.UpdatedAt().Equal(want.updatedAt) {
		t.Errorf("CreatedAt and UpdatedAt = (%v, %v), want (%v, %v)",
			got.CreatedAt(), got.UpdatedAt(), want.createdAt, want.updatedAt)
	}
}

// TestListBucketsSendsGetBucketAndDecodes pins the request ListBuckets sends, a GET of the bucket
// route with the project key and no user token, and the decoding of every accessor in both its
// states.
func TestListBucketsSendsGetBucketAndDecodes(t *testing.T) {
	mock := newMockStorageServer(t, http.StatusOK, listBody)

	result, err := mock.client(t).ListBuckets(t.Context())
	if err != nil {
		t.Fatalf("ListBuckets: %v", err)
	}

	want := recordedRequest{method: http.MethodGet, escapedPath: "/storage/v1/bucket", apiKey: testAPIKey}
	if requests := mock.requests(); len(requests) != 1 || requests[0] != want {
		t.Errorf("requests = %+v, want only %+v", requests, want)
	}
	buckets := result.Buckets()
	if len(buckets) != 2 {
		t.Fatalf("Buckets() holds %d buckets, want 2", len(buckets))
	}
	assertBucket(t, &buckets[0], expectedAvatars)
	assertBucket(t, &buckets[1], expectedPosters)
}

// TestBucketsReturnsACopy pins that rearranging the slice Buckets returns leaves the result's own
// list as it was.
func TestBucketsReturnsACopy(t *testing.T) {
	result, err := newMockStorageServer(t, http.StatusOK, listBody).client(t).ListBuckets(t.Context())
	if err != nil {
		t.Fatalf("ListBuckets: %v", err)
	}

	rearranged := result.Buckets()
	rearranged[0], rearranged[1] = rearranged[1], rearranged[0]

	if again := result.Buckets(); again[0].ID() != "avatars" {
		t.Errorf("Buckets()[0] after rearranging an earlier copy = %q, want %q", again[0].ID(), "avatars")
	}
}

// TestGetBucketSendsGetBucketIDAndDecodes pins the request GetBucket sends and the decoding of the
// bucket it answers with.
func TestGetBucketSendsGetBucketIDAndDecodes(t *testing.T) {
	mock := newMockStorageServer(t, http.StatusOK, avatarsBody)

	result, err := mock.client(t).GetBucket(t.Context(), "avatars")
	if err != nil {
		t.Fatalf("GetBucket: %v", err)
	}

	want := recordedRequest{method: http.MethodGet, escapedPath: "/storage/v1/bucket/avatars", apiKey: testAPIKey}
	if requests := mock.requests(); len(requests) != 1 || requests[0] != want {
		t.Errorf("requests = %+v, want only %+v", requests, want)
	}
	assertBucket(t, result.Info(), expectedAvatars)
}

// TestGetBucketEncodesTheIDAsOneSegment pins the path rule for a bucket id. The id is one segment,
// with every byte outside the RFC 3986 unreserved set percent-encoded in uppercase hexadecimal.
func TestGetBucketEncodesTheIDAsOneSegment(t *testing.T) {
	testCases := []struct {
		name        string
		bucketID    string
		wantSegment string
	}{
		{name: "plain", bucketID: "avatars", wantSegment: "avatars"},
		{name: "every unreserved punctuation mark", bucketID: "AZaz09-._~", wantSegment: "AZaz09-._~"},
		{name: "space", bucketID: "my files", wantSegment: "my%20files"},
		{name: "question mark", bucketID: "what? Q1", wantSegment: "what%3F%20Q1"},
		{name: "slash", bucketID: "a/b", wantSegment: "a%2Fb"},
		{name: "plus", bucketID: "a+b", wantSegment: "a%2Bb"},
		{name: "percent", bucketID: "100%", wantSegment: "100%25"},
		{name: "reserved punctuation", bucketID: "!$&'()*,;=:@", wantSegment: "%21%24%26%27%28%29%2A%2C%3B%3D%3A%40"},
		{name: "multi-byte character", bucketID: "🎻 strings", wantSegment: "%F0%9F%8E%BB%20strings"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			mock := newMockStorageServer(t, http.StatusOK, avatarsBody)
			if _, err := mock.client(t).GetBucket(t.Context(), testCase.bucketID); err != nil {
				t.Fatalf("GetBucket: %v", err)
			}
			want := "/storage/v1/bucket/" + testCase.wantSegment
			if requests := mock.requests(); len(requests) != 1 || requests[0].escapedPath != want {
				t.Errorf("requests = %+v, want one to %s", requests, want)
			}
		})
	}
}

// TestGetBucketRefusesAnUnusableID pins that an empty id and a dot segment fail before any request
// is sent, since either would reach another route than the one for the bucket named.
func TestGetBucketRefusesAnUnusableID(t *testing.T) {
	testCases := []struct {
		name     string
		bucketID string
		want     error
	}{
		{name: "empty", bucketID: "", want: storage.ErrMissingBucketID},
		{name: "dot", bucketID: ".", want: storage.ErrDotSegment},
		{name: "dot dot", bucketID: "..", want: storage.ErrDotSegment},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			mock := newMockStorageServer(t, http.StatusOK, avatarsBody)
			result, err := mock.client(t).GetBucket(t.Context(), testCase.bucketID)
			if result != nil || !errors.Is(err, testCase.want) {
				t.Errorf("GetBucket = (%v, %v), want (nil, %v)", result, err, testCase.want)
			}
			if requests := mock.requests(); len(requests) != 0 {
				t.Errorf("requests = %+v, want none", requests)
			}
		})
	}
}

// TestServerFailureBecomesAnError pins how a non-2xx answer becomes an *Error. The service's code
// and message come from its JSON body, the status it means goes in ServiceStatus beside the status
// line's in HTTPStatus, and any other body is preserved whole in Message.
func TestServerFailureBecomesAnError(t *testing.T) {
	testCases := []struct {
		name              string
		status            int
		body              string
		wantCode          string
		wantMessage       string
		wantServiceStatus int
	}{
		{
			name:              "the service's envelope",
			status:            http.StatusBadRequest,
			body:              `{"statusCode":"404","code":"NoSuchBucket","error":"Bucket not found","message":"Bucket not found"}`,
			wantCode:          "NoSuchBucket",
			wantMessage:       "Bucket not found",
			wantServiceStatus: http.StatusNotFound,
		},
		{
			name:              "an envelope without a code",
			status:            http.StatusBadRequest,
			body:              `{"statusCode":"400","error":"Bad Request","message":"limit must be an integer"}`,
			wantMessage:       "limit must be an integer",
			wantServiceStatus: http.StatusBadRequest,
		},
		{
			name:              "a statusCode written as a number",
			status:            http.StatusBadRequest,
			body:              `{"statusCode":409,"code":"BucketAlreadyExists","error":"Duplicate","message":"The resource already exists"}`,
			wantCode:          "BucketAlreadyExists",
			wantMessage:       "The resource already exists",
			wantServiceStatus: http.StatusConflict,
		},
		{
			name:        "a statusCode that is not a number",
			status:      http.StatusBadRequest,
			body:        `{"statusCode":"unknown","code":"InvalidRequest","message":"Invalid request"}`,
			wantCode:    "InvalidRequest",
			wantMessage: "Invalid request",
		},
		{
			name:              "an envelope with an error label alone",
			status:            http.StatusInternalServerError,
			body:              `{"statusCode":"500","code":"InternalError","error":"Internal Server Error"}`,
			wantCode:          "InternalError",
			wantMessage:       "Internal Server Error",
			wantServiceStatus: http.StatusInternalServerError,
		},
		{
			name:              "an envelope with a code alone",
			status:            http.StatusBadRequest,
			body:              `{"statusCode":"404","code":"NoSuchBucket"}`,
			wantCode:          "NoSuchBucket",
			wantMessage:       `{"statusCode":"404","code":"NoSuchBucket"}`,
			wantServiceStatus: http.StatusNotFound,
		},
		{
			name:        "HTML from an intermediary",
			status:      http.StatusBadGateway,
			body:        `<html><body>Bad Gateway</body></html>`,
			wantMessage: `<html><body>Bad Gateway</body></html>`,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			result, err := newMockStorageServer(t, testCase.status, testCase.body).client(t).ListBuckets(t.Context())
			serverError, ok := errors.AsType[*storage.Error](err)
			if result != nil || !ok {
				t.Fatalf("ListBuckets = (%v, %v), want nil and a *storage.Error", result, err)
			}
			want := storage.Error{
				HTTPError: responses.HTTPError{
					HTTPStatus: testCase.status,
					Code:       testCase.wantCode,
					Message:    testCase.wantMessage,
				},
				ServiceStatus: testCase.wantServiceStatus,
			}
			if *serverError != want {
				t.Errorf("error = %+v, want %+v", *serverError, want)
			}
		})
	}
}

// TestWithAccessTokenProviderSendsTheBearer pins the per-user seam. A derived client sends the
// resolved token on the Authorization header beside the project key, and the client it derives from
// sends none, before and after.
func TestWithAccessTokenProviderSendsTheBearer(t *testing.T) {
	mock := newMockStorageServer(t, http.StatusOK, "[]")
	base := mock.client(t)
	user := base.WithAccessTokenProvider(configuration.NewAccessTokenProvider(endUserJWT))

	for _, client := range []*storage.Client{base, user, base} {
		if _, err := client.ListBuckets(t.Context()); err != nil {
			t.Fatalf("ListBuckets: %v", err)
		}
	}

	wantAuthorizations := []string{"", "Bearer " + endUserJWT, ""}
	requests := mock.requests()
	if len(requests) != len(wantAuthorizations) {
		t.Fatalf("received %d requests, want %d", len(requests), len(wantAuthorizations))
	}
	for index, request := range requests {
		if request.apiKey != testAPIKey || request.authorization != wantAuthorizations[index] {
			t.Errorf("request %d carried apikey %q and Authorization %q, want %q and %q",
				index, request.apiKey, request.authorization, testAPIKey, wantAuthorizations[index])
		}
	}
}

// TestWithAccessTokenProviderFailsClosed pins that a call through a derived client whose provider
// fails ends with the provider's error before any request is sent, so it never reaches the service
// under the project key's own role.
func TestWithAccessTokenProviderFailsClosed(t *testing.T) {
	sentinel := errors.New("token store unavailable")
	mock := newMockStorageServer(t, http.StatusOK, "[]")
	failing := func(context.Context) (string, error) { return "", sentinel }

	result, err := mock.client(t).WithAccessTokenProvider(failing).ListBuckets(t.Context())
	if result != nil || !errors.Is(err, sentinel) {
		t.Errorf("ListBuckets = (%v, %v), want (nil, %v)", result, err, sentinel)
	}
	if requests := mock.requests(); len(requests) != 0 {
		t.Errorf("requests = %+v, want none", requests)
	}
}

// TestWithAccessTokenProviderPanicsOnNil pins that a nil provider panics where it is passed.
func TestWithAccessTokenProviderPanicsOnNil(t *testing.T) {
	client, err := storage.New("https://PROJECT_ID.supabase.co", testAPIKey)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	const want = "storage: nil access token provider"
	defer func() {
		if recovered := recover(); recovered != want {
			t.Errorf("recover() = %v, want %q", recovered, want)
		}
	}()
	_ = client.WithAccessTokenProvider(nil)
}

// TestTransportFailureIsWrapped pins that a request which gets no answer fails with the transport's
// error wrapped, and returns no result.
func TestTransportFailureIsWrapped(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	server.Close()
	client, err := storage.New(server.URL, testAPIKey)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	result, err := client.ListBuckets(t.Context())
	if _, ok := errors.AsType[*url.Error](err); result != nil || !ok {
		t.Errorf("ListBuckets = (%v, %v), want nil and an error wrapping a *url.Error", result, err)
	}
}
