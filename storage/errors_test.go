package storage_test

import (
	"errors"
	"testing"

	"github.com/supabase/supabase-go/core/responses"
	"github.com/supabase/supabase-go/storage"
)

// TestErrorRendering pins Error's two rendered forms - with and without a service-supplied code -
// since these strings are what consumers log.
func TestErrorRendering(t *testing.T) {
	testCases := []struct {
		name  string
		value *storage.Error
		want  string
	}{
		{
			name:  "with code",
			value: &storage.Error{HTTPError: responses.HTTPError{HTTPStatus: 400, Code: "NoSuchBucket", Message: "Bucket not found"}, ServiceStatus: 404},
			want:  `storage: Bucket not found (code NoSuchBucket, HTTP 400)`,
		},
		{
			name:  "without code",
			value: &storage.Error{HTTPError: responses.HTTPError{HTTPStatus: 502, Message: "bad gateway"}},
			want:  `storage: bad gateway (HTTP 502)`,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := testCase.value.Error(); got != testCase.want {
				t.Errorf("Error() = %q, want %q", got, testCase.want)
			}
		})
	}
}

// TestErrorMatchesWithErrorsAs pins the error-model contract that callers branch on *Error with a
// single errors.As, and that a body-parsed Error has no underlying cause to unwrap.
func TestErrorMatchesWithErrorsAs(t *testing.T) {
	var err error = &storage.Error{HTTPError: responses.HTTPError{HTTPStatus: 400, Code: "NoSuchBucket", Message: "missing"}, ServiceStatus: 404}

	var matched *storage.Error
	if !errors.As(err, &matched) {
		t.Fatal("errors.As failed to match *storage.Error")
	}
	if matched.Code != "NoSuchBucket" || matched.HTTPStatus != 400 || matched.ServiceStatus != 404 {
		t.Errorf("matched fields = %+v", matched)
	}
	if errors.Unwrap(err) != nil {
		t.Error("body-parsed Error should have no underlying cause")
	}
}
