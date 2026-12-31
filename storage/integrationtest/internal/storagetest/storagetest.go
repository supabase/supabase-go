// Package storagetest provides the helpers the storage module's integration tests share across
// postures.
package storagetest

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/supabase/supabase-go/storage"
)

// NewClient wires a Storage client at the local Supabase stack, holding the API key that
// credentials returns.
func NewClient(t *testing.T, credentials func(*testing.T) (projectURL, apiKey string)) *storage.Client {
	t.Helper()
	projectURL, apiKey := credentials(t)
	client, err := storage.New(projectURL, apiKey)
	if err != nil {
		t.Fatalf("storage.New: %v", err)
	}
	return client
}

// AssertServerError asserts that err is a *storage.Error carrying code, with httpStatus on the
// status line and serviceStatus in the body, and that result, the value returned beside it, is nil.
func AssertServerError[T any](t *testing.T, result *T, err error, httpStatus, serviceStatus int, code string) {
	t.Helper()
	serverError, ok := errors.AsType[*storage.Error](err)
	if result != nil || !ok || serverError.HTTPStatus != httpStatus || serverError.ServiceStatus != serviceStatus ||
		serverError.Code != code {
		t.Errorf("result and error = (%v, %v), want nil and *storage.Error with HTTP %d, service status %d and code %s",
			result, err, httpStatus, serviceStatus, code)
	}
}

// UniqueName returns a name unique to this test run, for a bucket id or a key segment, built from
// prefix, digits and a hyphen so that it travels in a URL as it is.
func UniqueName(prefix string) string {
	return fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano())
}
