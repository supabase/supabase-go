package storage_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/supabase/supabase-go/core/responses"
	"github.com/supabase/supabase-go/storage"
	"github.com/supabase/supabase-go/storage/bucketsettings"
)

// decodeBody decodes the JSON body of a recorded request.
func decodeBody(t *testing.T, body string) map[string]any {
	t.Helper()
	var decoded map[string]any
	if err := json.Unmarshal([]byte(body), &decoded); err != nil {
		t.Fatalf("request body %q: %v", body, err)
	}
	return decoded
}

// TestCreateBucketSendsTheIDAndTheChosenSettings pins the request CreateBucket sends, a JSON POST
// of the bucket route naming the id as both id and name and carrying each setting an option chose
// and no other, and the decoding of the name the service answers with.
func TestCreateBucketSendsTheIDAndTheChosenSettings(t *testing.T) {
	testCases := []struct {
		name    string
		options []bucketsettings.Option
		want    map[string]any
	}{
		{
			name: "a bare call sends the id and name alone",
			want: map[string]any{"id": "avatars", "name": "avatars"},
		},
		{
			name:    "WithPublic true",
			options: []bucketsettings.Option{bucketsettings.WithPublic(true)},
			want:    map[string]any{"id": "avatars", "name": "avatars", "public": true},
		},
		{
			name:    "WithPublic false is sent, not left out",
			options: []bucketsettings.Option{bucketsettings.WithPublic(false)},
			want:    map[string]any{"id": "avatars", "name": "avatars", "public": false},
		},
		{
			name:    "WithFileSizeLimit",
			options: []bucketsettings.Option{bucketsettings.WithFileSizeLimit(1048576)},
			want:    map[string]any{"id": "avatars", "name": "avatars", "file_size_limit": float64(1048576)},
		},
		{
			name:    "WithAllowedMIMETypes",
			options: []bucketsettings.Option{bucketsettings.WithAllowedMIMETypes("image/png", "image/gif")},
			want:    map[string]any{"id": "avatars", "name": "avatars", "allowed_mime_types": []any{"image/png", "image/gif"}},
		},
		{
			name:    "WithAllowedMIMETypes with no arguments sends null",
			options: []bucketsettings.Option{bucketsettings.WithAllowedMIMETypes()},
			want:    map[string]any{"id": "avatars", "name": "avatars", "allowed_mime_types": nil},
		},
		{
			name:    "the last option for a setting wins",
			options: []bucketsettings.Option{bucketsettings.WithPublic(true), bucketsettings.WithPublic(false)},
			want:    map[string]any{"id": "avatars", "name": "avatars", "public": false},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			mock := newMockStorageServer(t, http.StatusOK, `{"name":"avatars"}`)

			result, err := mock.client(t).CreateBucket(t.Context(), "avatars", testCase.options...)
			if err != nil {
				t.Fatalf("CreateBucket: %v", err)
			}
			if result.Name() != "avatars" {
				t.Errorf("Name() = %q, want %q", result.Name(), "avatars")
			}

			requests := mock.requests()
			if len(requests) != 1 {
				t.Fatalf("received %d requests, want 1", len(requests))
			}
			request := requests[0]
			if request.method != http.MethodPost || request.escapedPath != "/storage/v1/bucket" ||
				request.apiKey != testAPIKey || request.contentType != "application/json" {
				t.Errorf("request = %+v, want a JSON POST of /storage/v1/bucket with the project key", request)
			}
			if sent := decodeBody(t, request.body); !reflect.DeepEqual(sent, testCase.want) {
				t.Errorf("body = %v, want %v", sent, testCase.want)
			}
		})
	}
}

// TestCreateBucketSendsTheIDAsGiven pins that CreateBucket sends an id in the request body as it
// was given, an empty id and a dot segment included, so the service's own judgment of a bucket
// name is what the caller receives.
func TestCreateBucketSendsTheIDAsGiven(t *testing.T) {
	testCases := []struct {
		name     string
		bucketID string
	}{
		{name: "empty", bucketID: ""},
		{name: "dot", bucketID: "."},
		{name: "slash", bucketID: "a/b"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			mock := newMockStorageServer(t, http.StatusOK, `{"name":"a/b"}`)
			if _, err := mock.client(t).CreateBucket(t.Context(), testCase.bucketID); err != nil {
				t.Fatalf("CreateBucket: %v", err)
			}
			requests := mock.requests()
			if len(requests) != 1 {
				t.Fatalf("received %d requests, want 1", len(requests))
			}
			want := map[string]any{"id": testCase.bucketID, "name": testCase.bucketID}
			if sent := decodeBody(t, requests[0].body); !reflect.DeepEqual(sent, want) {
				t.Errorf("body = %v, want %v", sent, want)
			}
		})
	}
}

// TestUpdateBucketSendsOnlyTheChosenSettings pins the request UpdateBucket sends, a JSON PUT of the
// bucket's route carrying each setting an option chose and no other, down to the empty object of a
// call that chose none, which is sent for the service to judge.
func TestUpdateBucketSendsOnlyTheChosenSettings(t *testing.T) {
	testCases := []struct {
		name    string
		options []bucketsettings.Option
		want    map[string]any
	}{
		{name: "no options send an empty object", want: map[string]any{}},
		{
			name:    "WithPublic false",
			options: []bucketsettings.Option{bucketsettings.WithPublic(false)},
			want:    map[string]any{"public": false},
		},
		{
			name:    "WithFileSizeLimit",
			options: []bucketsettings.Option{bucketsettings.WithFileSizeLimit(10)},
			want:    map[string]any{"file_size_limit": float64(10)},
		},
		{
			name:    "WithAllowedMIMETypes",
			options: []bucketsettings.Option{bucketsettings.WithAllowedMIMETypes("image/png")},
			want:    map[string]any{"allowed_mime_types": []any{"image/png"}},
		},
		{
			name: "every setting",
			options: []bucketsettings.Option{
				bucketsettings.WithPublic(true),
				bucketsettings.WithFileSizeLimit(10),
				bucketsettings.WithAllowedMIMETypes("image/png"),
			},
			want: map[string]any{"public": true, "file_size_limit": float64(10), "allowed_mime_types": []any{"image/png"}},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			mock := newMockStorageServer(t, http.StatusOK, `{"message":"Successfully updated"}`)

			result, err := mock.client(t).UpdateBucket(t.Context(), "avatars", testCase.options...)
			if result == nil || err != nil {
				t.Fatalf("UpdateBucket = (%v, %v), want a result and no error", result, err)
			}

			requests := mock.requests()
			if len(requests) != 1 {
				t.Fatalf("received %d requests, want 1", len(requests))
			}
			request := requests[0]
			if request.method != http.MethodPut || request.escapedPath != "/storage/v1/bucket/avatars" ||
				request.apiKey != testAPIKey || request.contentType != "application/json" {
				t.Errorf("request = %+v, want a JSON PUT of /storage/v1/bucket/avatars with the project key", request)
			}
			if sent := decodeBody(t, request.body); !reflect.DeepEqual(sent, testCase.want) {
				t.Errorf("body = %v, want %v", sent, testCase.want)
			}
		})
	}
}

// TestEmptyBucketAndDeleteBucketSendBodilessRequests pins the request each sends, a POST of the
// bucket's empty route and a DELETE of the bucket's route, with no body and no Content-Type.
func TestEmptyBucketAndDeleteBucketSendBodilessRequests(t *testing.T) {
	testCases := []struct {
		name string
		call func(t *testing.T, client *storage.Client)
		want recordedRequest
	}{
		{
			name: "EmptyBucket",
			call: func(t *testing.T, client *storage.Client) {
				result, err := client.EmptyBucket(t.Context(), "avatars")
				if result == nil || err != nil {
					t.Fatalf("EmptyBucket = (%v, %v), want a result and no error", result, err)
				}
			},
			want: recordedRequest{method: http.MethodPost, escapedPath: "/storage/v1/bucket/avatars/empty", apiKey: testAPIKey},
		},
		{
			name: "DeleteBucket",
			call: func(t *testing.T, client *storage.Client) {
				result, err := client.DeleteBucket(t.Context(), "avatars")
				if result == nil || err != nil {
					t.Fatalf("DeleteBucket = (%v, %v), want a result and no error", result, err)
				}
			},
			want: recordedRequest{method: http.MethodDelete, escapedPath: "/storage/v1/bucket/avatars", apiKey: testAPIKey},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			mock := newMockStorageServer(t, http.StatusOK, `{"message":"Successfully deleted"}`)
			testCase.call(t, mock.client(t))
			if requests := mock.requests(); len(requests) != 1 || requests[0] != testCase.want {
				t.Errorf("requests = %+v, want only %+v", requests, testCase.want)
			}
		})
	}
}

// bucketWrite is one write that addresses a bucket by its id in the request path. call reports
// whether the result was nil beside the error it returned.
type bucketWrite struct {
	name string
	call func(ctx context.Context, client *storage.Client, bucketID string) (resultIsNil bool, err error)
}

// bucketWrites lists the writes that address a bucket by its id in the request path.
var bucketWrites = []bucketWrite{
	{name: "UpdateBucket", call: func(ctx context.Context, client *storage.Client, bucketID string) (bool, error) {
		result, err := client.UpdateBucket(ctx, bucketID, bucketsettings.WithPublic(true))
		return result == nil, err
	}},
	{name: "EmptyBucket", call: func(ctx context.Context, client *storage.Client, bucketID string) (bool, error) {
		result, err := client.EmptyBucket(ctx, bucketID)
		return result == nil, err
	}},
	{name: "DeleteBucket", call: func(ctx context.Context, client *storage.Client, bucketID string) (bool, error) {
		result, err := client.DeleteBucket(ctx, bucketID)
		return result == nil, err
	}},
}

// TestBucketWritesEncodeTheIDAsOneSegment pins that each write addressing a bucket in the path
// sends the id through the same segment encoding as GetBucket.
func TestBucketWritesEncodeTheIDAsOneSegment(t *testing.T) {
	for _, operation := range bucketWrites {
		t.Run(operation.name, func(t *testing.T) {
			mock := newMockStorageServer(t, http.StatusOK, `{"message":"ok"}`)
			if resultIsNil, err := operation.call(t.Context(), mock.client(t), "what? Q1"); resultIsNil || err != nil {
				t.Fatalf("%s = (nil result %t, %v), want a result and no error", operation.name, resultIsNil, err)
			}
			requests := mock.requests()
			if len(requests) != 1 || !strings.HasPrefix(requests[0].escapedPath, "/storage/v1/bucket/what%3F%20Q1") {
				t.Errorf("requests = %+v, want one under /storage/v1/bucket/what%%3F%%20Q1", requests)
			}
		})
	}
}

// TestBucketWritesRefuseAnUnusableID pins that each write addressing a bucket in the path fails for
// an empty id and a dot segment before any request is sent, as GetBucket does.
func TestBucketWritesRefuseAnUnusableID(t *testing.T) {
	testCases := []struct {
		name     string
		bucketID string
		want     error
	}{
		{name: "empty", bucketID: "", want: storage.ErrMissingBucketID},
		{name: "dot", bucketID: ".", want: storage.ErrDotSegment},
		{name: "dot dot", bucketID: "..", want: storage.ErrDotSegment},
	}
	for _, operation := range bucketWrites {
		for _, testCase := range testCases {
			t.Run(operation.name+" "+testCase.name, func(t *testing.T) {
				mock := newMockStorageServer(t, http.StatusOK, `{"message":"ok"}`)
				resultIsNil, err := operation.call(t.Context(), mock.client(t), testCase.bucketID)
				if !resultIsNil || !errors.Is(err, testCase.want) {
					t.Errorf("%s = (nil result %t, %v), want (nil, %v)", operation.name, resultIsNil, err, testCase.want)
				}
				if requests := mock.requests(); len(requests) != 0 {
					t.Errorf("requests = %+v, want none", requests)
				}
			})
		}
	}
}

// TestBucketWriteFailuresBecomeErrors pins that each write shapes the service's refusal into an
// *Error carrying the code and both statuses, the HTTP 403 of a refused role included, and returns
// no result.
func TestBucketWriteFailuresBecomeErrors(t *testing.T) {
	testCases := []struct {
		name   string
		status int
		body   string
		call   func(ctx context.Context, client *storage.Client) (resultIsNil bool, err error)
		want   storage.Error
	}{
		{
			name:   "CreateBucket of an id in use",
			status: http.StatusBadRequest,
			body:   `{"statusCode":"409","code":"BucketAlreadyExists","error":"Duplicate","message":"The resource already exists"}`,
			call: func(ctx context.Context, client *storage.Client) (bool, error) {
				result, err := client.CreateBucket(ctx, "avatars")
				return result == nil, err
			},
			want: storage.Error{
				HTTPError:     responses.HTTPError{HTTPStatus: http.StatusBadRequest, Code: "BucketAlreadyExists", Message: "The resource already exists"},
				ServiceStatus: http.StatusConflict,
			},
		},
		{
			name:   "UpdateBucket of a bucket that does not exist",
			status: http.StatusBadRequest,
			body:   `{"statusCode":"404","code":"NoSuchBucket","error":"Bucket not found","message":"Bucket not found"}`,
			call: func(ctx context.Context, client *storage.Client) (bool, error) {
				result, err := client.UpdateBucket(ctx, "avatars", bucketsettings.WithPublic(true))
				return result == nil, err
			},
			want: storage.Error{
				HTTPError:     responses.HTTPError{HTTPStatus: http.StatusBadRequest, Code: "NoSuchBucket", Message: "Bucket not found"},
				ServiceStatus: http.StatusNotFound,
			},
		},
		{
			name:   "EmptyBucket by a refused role",
			status: http.StatusForbidden,
			body:   `{"statusCode":"403","code":"AccessDenied","error":"Unauthorized","message":"Access denied: Invalid role"}`,
			call: func(ctx context.Context, client *storage.Client) (bool, error) {
				result, err := client.EmptyBucket(ctx, "avatars")
				return result == nil, err
			},
			want: storage.Error{
				HTTPError:     responses.HTTPError{HTTPStatus: http.StatusForbidden, Code: "AccessDenied", Message: "Access denied: Invalid role"},
				ServiceStatus: http.StatusForbidden,
			},
		},
		{
			name:   "DeleteBucket of a bucket holding files",
			status: http.StatusBadRequest,
			body:   `{"statusCode":"409","code":"ResourceNotEmpty","error":"ResourceNotEmpty","message":"The bucket you tried to delete is not empty"}`,
			call: func(ctx context.Context, client *storage.Client) (bool, error) {
				result, err := client.DeleteBucket(ctx, "avatars")
				return result == nil, err
			},
			want: storage.Error{
				HTTPError:     responses.HTTPError{HTTPStatus: http.StatusBadRequest, Code: "ResourceNotEmpty", Message: "The bucket you tried to delete is not empty"},
				ServiceStatus: http.StatusConflict,
			},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			mock := newMockStorageServer(t, testCase.status, testCase.body)
			resultIsNil, err := testCase.call(t.Context(), mock.client(t))
			serverError, ok := errors.AsType[*storage.Error](err)
			if !resultIsNil || !ok {
				t.Fatalf("call = (nil result %t, %v), want nil and a *storage.Error", resultIsNil, err)
			}
			if *serverError != testCase.want {
				t.Errorf("error = %+v, want %+v", *serverError, testCase.want)
			}
		})
	}
}
