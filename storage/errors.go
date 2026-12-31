package storage

import (
	"cmp"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/supabase/supabase-go/core/responses"
)

// storageError is a string-backed error type. Its values can be declared as compile-time constants
// and matched with [errors.Is].
type storageError string

func (e storageError) Error() string { return "storage: " + string(e) }

// ErrMissingBucketID is reported when the given bucket id is empty, before any request is sent.
const ErrMissingBucketID = storageError("bucket ID is required")

// ErrDotSegment is reported when the given bucket id, or a segment of the given key, is "." or
// "..", before any request is sent. HTTP clients and proxies resolve such a segment out of a path,
// so the request would have reached another resource than the one named and succeed against it.
const ErrDotSegment = storageError("path segment must not be . or ..")

// ErrBodyConsumed is reported by [DownloadStreamResult.WriteTo] and
// [DownloadStreamResult.WriteToFileAtPath] when the body has already been handed over, by an
// earlier call of either or by [DownloadStreamResult.Body], before anything is written.
const ErrBodyConsumed = storageError("body has already been consumed")

// Error is the typed failure returned when the Storage service answers a request with a non-2xx
// status, carrying the service's reported [error code] and message alongside the HTTP status. Code
// holds the error code, such as NoSuchBucket or AccessDenied, and is the field to branch on.
//
// The service answers nearly every failure with HTTP 400 and states the status it means in the
// body, such as 404 for a bucket that does not exist, which ServiceStatus carries.
//
// [error code]: https://supabase.com/docs/guides/storage/debugging/error-codes
type Error struct {
	responses.HTTPError

	// ServiceStatus is the HTTP status the service reports in the body of its answer, the outcome
	// it means where HTTPStatus is 400. Zero when the body stated none.
	ServiceStatus int
}

// Error renders the failure as "storage: <message> (code <code>, HTTP <status>)", omitting the code
// clause when the service supplied no code.
func (e *Error) Error() string {
	return "storage: " + e.HTTPError.Error()
}

// MaxBytesError is the failure a download reports when the body holds more bytes than the cap
// [github.com/supabase/supabase-go/storage/downloadoptions.WithMaxBytes] set, which Limit carries.
// ContentLength is the length the response declared, or -1 when it declared none or the transport
// decoded the body, so the bytes beyond the cap are ContentLength less Limit when it is known.
// [Bucket.Download] returns it with the connection closed and nothing of the body kept, and a read
// of [DownloadStreamResult.Body], a [DownloadStreamResult.WriteTo] or a
// [DownloadStreamResult.WriteToFileAtPath] fails with it on the read that would pass the cap, with
// nothing beyond the cap handed out.
type MaxBytesError struct {
	Limit         int64
	ContentLength int64
}

// Error renders the failure as "storage: download exceeds the cap of <limit> bytes".
func (e *MaxBytesError) Error() string {
	return "storage: download exceeds the cap of " + strconv.FormatInt(e.Limit, 10) + " bytes"
}

// errorBody is the JSON shape of the Storage service's error responses, carrying the status the
// service means, its error code, a short error label and the human-readable message.
type errorBody struct {
	StatusCode json.RawMessage `json:"statusCode"`
	Code       string          `json:"code"`
	Error      string          `json:"error"`
	Message    string          `json:"message"`
}

// parseServiceStatus reads the body's statusCode as a number, whether written as a string of digits
// or as a JSON number, and as zero when it is absent or anything else.
func parseServiceStatus(statusCode json.RawMessage) int {
	status, err := strconv.Atoi(strings.Trim(string(statusCode), `"`))
	if err != nil {
		return 0
	}
	return status
}

// newError builds an [*Error] from a non-2xx response. A body that is a JSON object supplies the
// code and the service status, and the message, which falls back to the error label and then to the
// body itself. Any other body (for example, HTML from an intermediary) is preserved raw in Message
// so no diagnostic information is lost, carrying no code and no service status.
func newError(httpStatus int, responseBody []byte) *Error {
	var parsed errorBody
	if err := json.Unmarshal(responseBody, &parsed); err != nil {
		return &Error{HTTPError: responses.HTTPError{
			HTTPStatus: httpStatus,
			Message:    string(responseBody),
		}}
	}
	return &Error{
		HTTPError: responses.HTTPError{
			HTTPStatus: httpStatus,
			Code:       parsed.Code,
			Message:    cmp.Or(parsed.Message, parsed.Error, string(responseBody)),
		},
		ServiceStatus: parseServiceStatus(parsed.StatusCode),
	}
}
