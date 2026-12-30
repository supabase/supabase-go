package storage_test

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/supabase/supabase-go/core/configuration"
	"github.com/supabase/supabase-go/core/responses"
	"github.com/supabase/supabase-go/storage"
	"github.com/supabase/supabase-go/storage/fileoptions"
)

const (
	// storedFileID is the id of the file the stand-in service reports storing.
	storedFileID = "7d6a4d7e-5f1b-4d8e-9f0a-2b3c4d5e6f70"

	// storedFileBody is the service's answer to an upload or an update that succeeded.
	storedFileBody = `{"Id":"` + storedFileID + `","Key":"avatars/folder/cat.png","version":"1"}`

	// catPath is the escaped path of the file that the upload and update tests store.
	catPath = "/storage/v1/object/avatars/folder/cat.png"
)

// TestUploadSendsTheBodyAndTheChosenHeaders pins the request an upload sends, a POST to the object
// route of the key with the body as given, a header for what an option set and none for what no
// option set. The body's length is declared when its type tells net/http the length or when an
// option states it, and the body is sent chunked otherwise, which the server sees as a length of
// -1. The result carries the id and the full path the service answered.
func TestUploadSendsTheBodyAndTheChosenHeaders(t *testing.T) {
	testCases := []struct {
		name    string
		body    io.Reader
		options []fileoptions.UploadOption
		want    recordedRequest
	}{
		{
			name: "no options and a body of unknown length",
			body: io.MultiReader(strings.NewReader("cat")),
			want: recordedRequest{method: http.MethodPost, escapedPath: catPath, apiKey: testAPIKey, body: "cat", contentLength: -1},
		},
		{
			name: "a body whose type tells its length",
			body: strings.NewReader("cat"),
			want: recordedRequest{method: http.MethodPost, escapedPath: catPath, apiKey: testAPIKey, body: "cat", contentLength: 3},
		},
		{
			name: "every option",
			body: io.MultiReader(strings.NewReader("cat")),
			options: []fileoptions.UploadOption{
				fileoptions.WithContentType("image/png"),
				fileoptions.WithCacheControl("max-age=3600"),
				fileoptions.WithContentLength(3),
				fileoptions.WithUpsert(),
			},
			want: recordedRequest{
				method:        http.MethodPost,
				escapedPath:   catPath,
				apiKey:        testAPIKey,
				contentType:   "image/png",
				cacheControl:  "max-age=3600",
				upsert:        "true",
				body:          "cat",
				contentLength: 3,
			},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			mock := newMockStorageServer(t, http.StatusOK, storedFileBody)

			result, err := mock.client(t).From("avatars").Upload(t.Context(), "folder/cat.png", testCase.body, testCase.options...)
			if err != nil {
				t.Fatalf("Upload: %v", err)
			}
			if result.ID() != storedFileID || result.FullPath() != "avatars/folder/cat.png" {
				t.Errorf("result = (%q, %q), want (%q, %q)", result.ID(), result.FullPath(), storedFileID, "avatars/folder/cat.png")
			}
			if got := mock.requests(); len(got) != 1 || got[0] != testCase.want {
				t.Errorf("requests = %+v, want only %+v", got, testCase.want)
			}
		})
	}
}

// TestUpdateSendsAPut pins the request an update sends, a PUT to the object route of the key with
// the body and the headers the options set and no x-upsert, which the signature leaves no way to
// ask for.
func TestUpdateSendsAPut(t *testing.T) {
	mock := newMockStorageServer(t, http.StatusOK, storedFileBody)

	result, err := mock.client(t).From("avatars").Update(t.Context(), "folder/cat.png", strings.NewReader("cat"),
		fileoptions.WithContentType("image/png"))
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if result.ID() != storedFileID || result.FullPath() != "avatars/folder/cat.png" {
		t.Errorf("result = (%q, %q), want (%q, %q)", result.ID(), result.FullPath(), storedFileID, "avatars/folder/cat.png")
	}
	want := recordedRequest{
		method:        http.MethodPut,
		escapedPath:   catPath,
		apiKey:        testAPIKey,
		contentType:   "image/png",
		body:          "cat",
		contentLength: 3,
	}
	if got := mock.requests(); len(got) != 1 || got[0] != want {
		t.Errorf("requests = %+v, want only %+v", got, want)
	}
}

// TestUploadEncodesTheKeySegmentBySegment pins the path rule on keys. The bucket id is one segment,
// the key is split at every "/" and each segment is percent-encoded over its bytes, so a space, a
// "?" and a "%" travel encoded, and an empty segment from a leading, trailing or doubled "/" or
// from an empty key is kept.
func TestUploadEncodesTheKeySegmentBySegment(t *testing.T) {
	testCases := []struct {
		bucketID, key, want string
	}{
		{"my files", "reports/what? Q1.pdf", "/storage/v1/object/my%20files/reports/what%3F%20Q1.pdf"},
		{"avatars", "100%.png", "/storage/v1/object/avatars/100%25.png"},
		{"avatars", "/leading", "/storage/v1/object/avatars//leading"},
		{"avatars", "trailing/", "/storage/v1/object/avatars/trailing/"},
		{"avatars", "a//b", "/storage/v1/object/avatars/a//b"},
		{"avatars", "", "/storage/v1/object/avatars/"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.bucketID+"/"+testCase.key, func(t *testing.T) {
			mock := newMockStorageServer(t, http.StatusOK, storedFileBody)

			if _, err := mock.client(t).From(testCase.bucketID).Upload(t.Context(), testCase.key, strings.NewReader("x")); err != nil {
				t.Fatalf("Upload: %v", err)
			}
			if got := mock.requests(); len(got) != 1 || got[0].escapedPath != testCase.want {
				t.Errorf("requests = %+v, want one with the escaped path %q", got, testCase.want)
			}
		})
	}
}

// TestFileWritesRefuseAnUnusablePathBeforeAnyRequest pins the refusals on both calls. A "." or ".."
// segment anywhere in the key, or as the bucket id, is ErrDotSegment and an empty bucket id is
// ErrMissingBucketID, each before any request is sent.
func TestFileWritesRefuseAnUnusablePathBeforeAnyRequest(t *testing.T) {
	testCases := []struct {
		bucketID, key string
		want          error
	}{
		{"avatars", "a/../b", storage.ErrDotSegment},
		{"avatars", "./a", storage.ErrDotSegment},
		{"avatars", "a/.", storage.ErrDotSegment},
		{"avatars", ".", storage.ErrDotSegment},
		{"..", "a", storage.ErrDotSegment},
		{"", "a", storage.ErrMissingBucketID},
	}
	for _, testCase := range testCases {
		t.Run(testCase.bucketID+"/"+testCase.key, func(t *testing.T) {
			mock := newMockStorageServer(t, http.StatusOK, storedFileBody)
			bucket := mock.client(t).From(testCase.bucketID)

			uploaded, uploadErr := bucket.Upload(t.Context(), testCase.key, strings.NewReader("x"))
			updated, updateErr := bucket.Update(t.Context(), testCase.key, strings.NewReader("x"))
			if uploaded != nil || updated != nil || !errors.Is(uploadErr, testCase.want) || !errors.Is(updateErr, testCase.want) {
				t.Errorf("Upload and Update = (%v, %v) and (%v, %v), want nil results and %v",
					uploaded, uploadErr, updated, updateErr, testCase.want)
			}
			if got := mock.requests(); len(got) != 0 {
				t.Errorf("requests = %+v, want none", got)
			}
		})
	}
}

// TestUploadHandsTheBodyToTheTransportUnread pins the memory contract. The caller's reader reaches
// the transport before a byte of it has been read, so the body is streamed by net/http rather than
// read into memory by the module, and the transport reads exactly the caller's bytes.
func TestUploadHandsTheBodyToTheTransportUnread(t *testing.T) {
	source := &countingReader{Reader: strings.NewReader("the whole file")}
	var readsOnEntry int
	var received string
	transport := roundTripperFunc(func(request *http.Request) (*http.Response, error) {
		readsOnEntry = source.reads
		body, err := io.ReadAll(request.Body)
		if err != nil {
			t.Errorf("reading the request body: %v", err)
		}
		received = string(body)
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(storedFileBody))}, nil
	})
	client, err := storage.New("https://PROJECT_ID.supabase.co", testAPIKey,
		configuration.WithHTTPClient(&http.Client{Transport: transport}))
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	if _, err := client.From("avatars").Upload(t.Context(), "cat.png", source); err != nil {
		t.Fatalf("Upload: %v", err)
	}
	if readsOnEntry != 0 || received != "the whole file" {
		t.Errorf("the transport saw %d reads on entry and the body %q, want none and the whole file", readsOnEntry, received)
	}
}

// TestUploadAsAnEndUserSendsTheBearer pins that a Bucket from a client carrying an access token
// provider sends the token on the upload, beside the apikey header.
func TestUploadAsAnEndUserSendsTheBearer(t *testing.T) {
	mock := newMockStorageServer(t, http.StatusOK, storedFileBody)
	client := mock.client(t).WithAccessTokenProvider(configuration.NewAccessTokenProvider(endUserJWT))

	if _, err := client.From("avatars").Upload(t.Context(), "cat.png", strings.NewReader("cat")); err != nil {
		t.Fatalf("Upload: %v", err)
	}
	if got := mock.requests(); len(got) != 1 || got[0].authorization != "Bearer "+endUserJWT || got[0].apiKey != testAPIKey {
		t.Errorf("requests = %+v, want one carrying the bearer and the apikey", got)
	}
}

// TestFileWriteFailuresBecomeErrors pins that a refused upload is an *Error carrying the code and
// both statuses and returns no result.
func TestFileWriteFailuresBecomeErrors(t *testing.T) {
	testCases := []struct {
		name string
		body string
		want storage.Error
	}{
		{
			name: "a key in use",
			body: `{"statusCode":"409","error":"Duplicate","code":"KeyAlreadyExists","message":"The resource already exists"}`,
			want: storage.Error{
				HTTPError:     responses.HTTPError{HTTPStatus: http.StatusBadRequest, Code: "KeyAlreadyExists", Message: "The resource already exists"},
				ServiceStatus: http.StatusConflict,
			},
		},
		{
			name: "a body over the limit",
			body: `{"statusCode":"413","error":"Payload too large","code":"EntityTooLarge","message":"The object exceeded the maximum allowed size"}`,
			want: storage.Error{
				HTTPError:     responses.HTTPError{HTTPStatus: http.StatusBadRequest, Code: "EntityTooLarge", Message: "The object exceeded the maximum allowed size"},
				ServiceStatus: http.StatusRequestEntityTooLarge,
			},
		},
		{
			name: "a policy refusal",
			body: `{"statusCode":"403","error":"Unauthorized","code":"AccessDenied","message":"new row violates row-level security policy"}`,
			want: storage.Error{
				HTTPError:     responses.HTTPError{HTTPStatus: http.StatusBadRequest, Code: "AccessDenied", Message: "new row violates row-level security policy"},
				ServiceStatus: http.StatusForbidden,
			},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			mock := newMockStorageServer(t, http.StatusBadRequest, testCase.body)

			uploaded, err := mock.client(t).From("avatars").Upload(t.Context(), "cat.png", strings.NewReader("cat"))
			serverError, ok := errors.AsType[*storage.Error](err)
			if uploaded != nil || !ok {
				t.Fatalf("Upload = (%v, %v), want nil and a *storage.Error", uploaded, err)
			}
			if *serverError != testCase.want {
				t.Errorf("error = %+v, want %+v", *serverError, testCase.want)
			}
		})
	}
}
