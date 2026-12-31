package storage_test

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/supabase/supabase-go/core/configuration"
	"github.com/supabase/supabase-go/core/responses"
	"github.com/supabase/supabase-go/storage"
	"github.com/supabase/supabase-go/storage/downloadoptions"
)

// serveFile answers every request with content as a PNG whose length is declared, a whole file for
// either download call to read.
func serveFile(t *testing.T, content string) http.HandlerFunc {
	return func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "image/png")
		writer.Header().Set("Content-Length", strconv.Itoa(len(content)))
		if _, err := io.WriteString(writer, content); err != nil {
			t.Errorf("writing the body: %v", err)
		}
	}
}

// serveShort declares a body of a hundred bytes and sends five, then returns, which has the server
// close the connection, so a client reading the body meets its end before the declared length.
func serveShort(t *testing.T) http.HandlerFunc {
	return func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Length", "100")
		if _, err := io.WriteString(writer, "short"); err != nil {
			t.Errorf("writing the short body: %v", err)
		}
	}
}

// assertTransportError asserts that err wraps the unexpected end of file the transport reports for
// a body cut short, and is not an *Error, since no error body arrived.
func assertTransportError(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("error = %v, want io.ErrUnexpectedEOF wrapped", err)
	}
	if serverError, ok := errors.AsType[*storage.Error](err); ok {
		t.Errorf("error = %v, want no *storage.Error, got %+v", err, serverError)
	}
}

// assertDirectoryHolds asserts that directory holds the file named name, holding content, and
// nothing else, so no temporary file was left beside it.
func assertDirectoryHolds(t *testing.T, directory *os.Root, name, content string) {
	t.Helper()
	entries, err := fs.ReadDir(directory.FS(), ".")
	if err != nil {
		t.Fatalf("listing the directory: %v", err)
	}
	got, err := directory.ReadFile(name)
	if err != nil {
		t.Fatalf("reading %s back: %v", name, err)
	}
	if string(got) != content || len(entries) != 1 {
		t.Errorf("the directory holds %d entries and %s holds %q, want %s alone holding %q", len(entries), name, got, name, content)
	}
}

// errBrokenSink is the failure every write to a brokenWriter reports.
var errBrokenSink = errors.New("the sink is broken")

// brokenWriter is a sink that fails every write, as a connection that has gone away does.
type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, errBrokenSink }

// TestDownloadSendsAGetAndCollectsTheBody pins the request a download sends, a GET to the object
// route of the key carrying the apikey and the bearer and no body, that the result holds what the
// service answered and that Bytes hands out a copy.
func TestDownloadSendsAGetAndCollectsTheBody(t *testing.T) {
	mock := newMockStorageServer(t, http.StatusOK, "the bytes")
	client := mock.client(t).WithAccessTokenProvider(configuration.NewAccessTokenProvider(endUserJWT))

	result, err := client.From("my files").Download(t.Context(), "reports/what? Q1.pdf")
	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	content := result.Bytes()
	content[0] = 'X'
	if string(result.Bytes()) != "the bytes" {
		t.Errorf("Bytes() = %q after a copy was changed, want the bytes", result.Bytes())
	}
	want := recordedRequest{
		method:        http.MethodGet,
		escapedPath:   "/storage/v1/object/my%20files/reports/what%3F%20Q1.pdf",
		apiKey:        testAPIKey,
		authorization: "Bearer " + endUserJWT,
	}
	if got := mock.requests(); len(got) != 1 || got[0] != want {
		t.Errorf("requests = %+v, want %+v", got, want)
	}
}

// TestDownloadRefusesAnUnusablePathBeforeAnyRequest pins the refusals on both calls. A "." or ".."
// segment in the key or as the bucket id is ErrDotSegment and an empty bucket id is
// ErrMissingBucketID, each before any request is sent.
func TestDownloadRefusesAnUnusablePathBeforeAnyRequest(t *testing.T) {
	testCases := []struct {
		bucketID, key string
		want          error
	}{
		{"avatars", "a/../b", storage.ErrDotSegment},
		{"..", "a", storage.ErrDotSegment},
		{"", "a", storage.ErrMissingBucketID},
	}
	for _, testCase := range testCases {
		t.Run(testCase.bucketID+"/"+testCase.key, func(t *testing.T) {
			mock := newMockStorageServer(t, http.StatusOK, "the bytes")
			bucket := mock.client(t).From(testCase.bucketID)

			collected, collectErr := bucket.Download(t.Context(), testCase.key)
			streamed, streamErr := bucket.DownloadStream(t.Context(), testCase.key)
			if collected != nil || streamed != nil || !errors.Is(collectErr, testCase.want) || !errors.Is(streamErr, testCase.want) {
				t.Errorf("Download and DownloadStream = (%v, %v) and (%v, %v), want nil results and %v",
					collected, collectErr, streamed, streamErr, testCase.want)
			}
			if got := mock.requests(); len(got) != 0 {
				t.Errorf("requests = %+v, want none", got)
			}
		})
	}
}

// TestDownloadFailuresBecomeErrorsBeforeAnyStream pins that a non-2xx answer is read in full and
// returned as an *Error from either call, with no result and so no stream, carrying the code and
// both statuses of the service's envelope, or the HTTP status alone with the body as the message
// when the body is not that envelope, as an intermediary's HTML page is not.
func TestDownloadFailuresBecomeErrorsBeforeAnyStream(t *testing.T) {
	testCases := []struct {
		name   string
		status int
		body   string
		want   storage.Error
	}{
		{
			name:   "a key that does not exist",
			status: http.StatusBadRequest,
			body:   `{"statusCode":"404","error":"not_found","code":"NoSuchKey","message":"Object not found"}`,
			want: storage.Error{
				HTTPError:     responses.HTTPError{HTTPStatus: http.StatusBadRequest, Code: "NoSuchKey", Message: "Object not found"},
				ServiceStatus: http.StatusNotFound,
			},
		},
		{
			name:   "a body that is not the envelope",
			status: http.StatusBadGateway,
			body:   "<html>Bad Gateway</html>",
			want:   storage.Error{HTTPError: responses.HTTPError{HTTPStatus: http.StatusBadGateway, Message: "<html>Bad Gateway</html>"}},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			bucket := newMockStorageServer(t, testCase.status, testCase.body).client(t).From("avatars")

			collected, collectErr := bucket.Download(t.Context(), "cat.png")
			streamed, streamErr := bucket.DownloadStream(t.Context(), "cat.png")
			for name, err := range map[string]error{"Download": collectErr, "DownloadStream": streamErr} {
				serverError, ok := errors.AsType[*storage.Error](err)
				if !ok {
					t.Fatalf("%s: %v, want a *storage.Error", name, err)
				}
				if *serverError != testCase.want {
					t.Errorf("%s error = %+v, want %+v", name, *serverError, testCase.want)
				}
			}
			if collected != nil || streamed != nil {
				t.Errorf("results = (%v, %v), want nil and nil", collected, streamed)
			}
		})
	}
}

// TestDownloadStreamReturnsWhenTheHeadArrives pins when the streamed download returns, which is
// once the response head has and before any of the body. The stand-in service sends the head and
// then holds the body until the test releases it, so the call returning, with the status, the
// content type and the declared length read from the head, proves it waited for nothing more, and
// the body read after the release is the body entire.
func TestDownloadStreamReturnsWhenTheHeadArrives(t *testing.T) {
	release := make(chan struct{})
	releaseOnce := sync.OnceFunc(func() { close(release) })
	client := clientFor(t, func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "image/png")
		writer.Header().Set("Content-Length", "9")
		writer.WriteHeader(http.StatusOK)
		writer.(http.Flusher).Flush()
		<-release
		if _, err := io.WriteString(writer, "the bytes"); err != nil {
			t.Errorf("writing the body: %v", err)
		}
	})
	t.Cleanup(releaseOnce)

	result, err := client.From("avatars").DownloadStream(t.Context(), "cat.png")
	if err != nil {
		t.Fatalf("DownloadStream: %v", err)
	}
	if result.Status() != http.StatusOK || result.ContentType() != "image/png" || result.ContentLength() != 9 ||
		result.Header().Get("Content-Type") != "image/png" {
		t.Errorf("head = (%d, %q, %d), want (200, image/png, 9)", result.Status(), result.ContentType(), result.ContentLength())
	}
	releaseOnce()
	body, err := io.ReadAll(result.Body())
	if err = errors.Join(err, result.Body().Close()); err != nil {
		t.Fatalf("reading the body: %v", err)
	}
	if string(body) != "the bytes" {
		t.Errorf("body = %q, want the bytes", body)
	}
}

// TestDownloadCollectsUnderTheCap pins the cap on a collection. No cap collects the whole body, a
// body that fits the cap, exactly or with room, is collected whole and a body that passes the cap
// fails as MaxBytesError naming the cap and the length the service declared, with no result.
func TestDownloadCollectsUnderTheCap(t *testing.T) {
	testCases := []struct {
		name    string
		options []downloadoptions.Option
		exceeds bool
	}{
		{name: "no cap"},
		{name: "a cap the body fits exactly", options: []downloadoptions.Option{downloadoptions.WithMaxBytes(9)}},
		{name: "a cap the body passes", options: []downloadoptions.Option{downloadoptions.WithMaxBytes(8)}, exceeds: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			client := clientFor(t, serveFile(t, "the bytes"))

			result, err := client.From("avatars").Download(t.Context(), "cat.png", testCase.options...)
			if testCase.exceeds {
				exceeded, ok := errors.AsType[*storage.MaxBytesError](err)
				if result != nil || !ok || exceeded.Limit != 8 || exceeded.ContentLength != 9 {
					t.Fatalf("Download = (%v, %v), want nil and a *storage.MaxBytesError with Limit 8 and ContentLength 9", result, err)
				}
				if want := "storage: download exceeds the cap of 8 bytes"; err.Error() != want {
					t.Errorf("Error() = %q, want %q", err.Error(), want)
				}
				return
			}
			if err != nil {
				t.Fatalf("Download: %v", err)
			}
			if string(result.Bytes()) != "the bytes" || result.ContentType() != "image/png" {
				t.Errorf("result = (%q, %q), want (the bytes, image/png)", result.Bytes(), result.ContentType())
			}
		})
	}
}

// TestDownloadTakesANegativeCapAsZero pins that a cap below zero is a cap of zero, which the first
// byte of a body passes.
func TestDownloadTakesANegativeCapAsZero(t *testing.T) {
	client := clientFor(t, serveFile(t, "the bytes"))

	result, err := client.From("avatars").Download(t.Context(), "cat.png", downloadoptions.WithMaxBytes(-1))
	if exceeded, ok := errors.AsType[*storage.MaxBytesError](err); result != nil || !ok || exceeded.Limit != 0 {
		t.Errorf("Download = (%v, %v), want nil and a *storage.MaxBytesError with Limit 0", result, err)
	}
}

// TestDownloadStreamCapsTheBody pins the cap on a stream. No cap yields the whole body and so does
// a cap the body fits exactly, and a cap the body passes hands out the bytes up to it and fails the
// read that would pass it as MaxBytesError naming the cap and the declared length.
func TestDownloadStreamCapsTheBody(t *testing.T) {
	testCases := []struct {
		name    string
		options []downloadoptions.Option
		want    string
		exceeds bool
	}{
		{name: "no cap", want: "the bytes"},
		{name: "a cap the body fits exactly", options: []downloadoptions.Option{downloadoptions.WithMaxBytes(9)}, want: "the bytes"},
		{name: "a cap the body passes", options: []downloadoptions.Option{downloadoptions.WithMaxBytes(8)}, want: "the byte", exceeds: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			client := clientFor(t, serveFile(t, "the bytes"))

			result, err := client.From("avatars").DownloadStream(t.Context(), "cat.png", testCase.options...)
			if err != nil {
				t.Fatalf("DownloadStream: %v", err)
			}
			body, err := io.ReadAll(result.Body())
			if closeErr := result.Body().Close(); closeErr != nil {
				t.Errorf("closing the body: %v", closeErr)
			}
			if string(body) != testCase.want {
				t.Errorf("body = %q, want %q", body, testCase.want)
			}
			exceeded, ok := errors.AsType[*storage.MaxBytesError](err)
			switch {
			case testCase.exceeds && (!ok || exceeded.Limit != 8 || exceeded.ContentLength != 9):
				t.Errorf("error = %v, want a *storage.MaxBytesError with Limit 8 and ContentLength 9", err)
			case !testCase.exceeds && err != nil:
				t.Errorf("reading the body: %v", err)
			}
		})
	}
}

// TestWriteToUnderAPassedCapWritesTheBytesUpToIt pins that WriteTo under a cap the body passes
// writes the bytes up to the cap to w, counts them and fails as MaxBytesError naming the cap and
// the declared length.
func TestWriteToUnderAPassedCapWritesTheBytesUpToIt(t *testing.T) {
	client := clientFor(t, serveFile(t, "the bytes"))
	result, err := client.From("avatars").DownloadStream(t.Context(), "cat.png", downloadoptions.WithMaxBytes(8))
	if err != nil {
		t.Fatalf("DownloadStream: %v", err)
	}
	var sink bytes.Buffer
	written, err := result.WriteTo(&sink)
	if exceeded, ok := errors.AsType[*storage.MaxBytesError](err); !ok || exceeded.Limit != 8 || exceeded.ContentLength != 9 {
		t.Fatalf("WriteTo: %v, want a *storage.MaxBytesError with Limit 8 and ContentLength 9", err)
	}
	if written != 8 || sink.String() != "the byte" {
		t.Errorf("WriteTo wrote %d bytes, %q, want 8, the byte", written, sink.String())
	}
}

// TestWriteToFileAtPathUnderAPassedCapLeavesTheDestination pins that WriteToFileAtPath under a cap
// the body passes fails as MaxBytesError naming the cap and the declared length, leaving the
// destination as it was with no temporary file beside it.
func TestWriteToFileAtPathUnderAPassedCapLeavesTheDestination(t *testing.T) {
	directory := openTemporaryDirectory(t)
	if err := directory.WriteFile("cat.png", []byte("old"), 0o600); err != nil {
		t.Fatalf("writing the old file: %v", err)
	}
	client := clientFor(t, serveFile(t, "the bytes"))
	result, err := client.From("avatars").DownloadStream(t.Context(), "cat.png", downloadoptions.WithMaxBytes(8))
	if err != nil {
		t.Fatalf("DownloadStream: %v", err)
	}
	err = result.WriteToFileAtPath(filepath.Join(directory.Name(), "cat.png"))
	if exceeded, ok := errors.AsType[*storage.MaxBytesError](err); !ok || exceeded.Limit != 8 || exceeded.ContentLength != 9 {
		t.Fatalf("WriteToFileAtPath: %v, want a *storage.MaxBytesError with Limit 8 and ContentLength 9", err)
	}
	assertDirectoryHolds(t, directory, "cat.png", "old")
}

// TestDownloadOverTheCapClosesTheConnection pins what passing the cap does to the connection. The
// stand-in service streams without end until its client goes away, so the collection can only
// return by stopping of its own accord, and the service seeing its request's context end proves the
// connection was closed rather than drained. The wait on that has a bound that fails the test and
// never passes it. The stream declares no length, so the error reports -1 for it.
func TestDownloadOverTheCapClosesTheConnection(t *testing.T) {
	disconnected := make(chan struct{})
	stop := make(chan struct{})
	chunk := strings.Repeat("x", 64<<10)
	client := clientFor(t, func(writer http.ResponseWriter, request *http.Request) {
		defer close(disconnected)
		for {
			select {
			case <-request.Context().Done():
				return
			case <-stop:
				return
			default:
			}
			if _, err := io.WriteString(writer, chunk); err != nil {
				return
			}
			writer.(http.Flusher).Flush()
		}
	})
	t.Cleanup(func() { close(stop) })

	result, err := client.From("avatars").Download(t.Context(), "endless.bin", downloadoptions.WithMaxBytes(100<<10))
	if exceeded, ok := errors.AsType[*storage.MaxBytesError](err); result != nil || !ok || exceeded.Limit != 100<<10 || exceeded.ContentLength != -1 {
		t.Fatalf("Download = (%v, %v), want nil and a *storage.MaxBytesError with Limit %d and ContentLength -1", result, err, 100<<10)
	}
	select {
	case <-disconnected:
	case <-time.After(10 * time.Second):
		t.Fatal("the service still had its client 10s after the cap was passed, want the connection closed")
	}
}

// TestAShortBodyFailsDownload pins that a body shorter than its declared length fails Download as
// the transport's unexpected end of file, never an *Error, with no result.
func TestAShortBodyFailsDownload(t *testing.T) {
	result, err := clientFor(t, serveShort(t)).From("avatars").Download(t.Context(), "cat.png")
	if result != nil {
		t.Errorf("result = %v, want nil", result)
	}
	assertTransportError(t, err)
}

// TestAShortBodyFailsTheReadOfBody pins that a body shorter than its declared length fails the read
// of Body as the transport's unexpected end of file, never an *Error, after the stream call
// returned.
func TestAShortBodyFailsTheReadOfBody(t *testing.T) {
	result, err := clientFor(t, serveShort(t)).From("avatars").DownloadStream(t.Context(), "cat.png")
	if err != nil {
		t.Fatalf("DownloadStream: %v", err)
	}
	_, err = io.ReadAll(result.Body())
	assertTransportError(t, errors.Join(err, result.Body().Close()))
}

// TestAShortBodyFailsWriteTo pins that a body shorter than its declared length fails WriteTo as the
// transport's unexpected end of file, never an *Error, with the bytes that arrived counted.
func TestAShortBodyFailsWriteTo(t *testing.T) {
	result, err := clientFor(t, serveShort(t)).From("avatars").DownloadStream(t.Context(), "cat.png")
	if err != nil {
		t.Fatalf("DownloadStream: %v", err)
	}
	written, err := result.WriteTo(io.Discard)
	assertTransportError(t, err)
	if written != 5 {
		t.Errorf("WriteTo counted %d bytes, want the 5 that arrived", written)
	}
}

// TestAShortBodyFailsWriteToFileAtPath pins that a body shorter than its declared length fails
// WriteToFileAtPath as the transport's unexpected end of file, never an *Error.
func TestAShortBodyFailsWriteToFileAtPath(t *testing.T) {
	result, err := clientFor(t, serveShort(t)).From("avatars").DownloadStream(t.Context(), "cat.png")
	if err != nil {
		t.Fatalf("DownloadStream: %v", err)
	}
	assertTransportError(t, result.WriteToFileAtPath(filepath.Join(t.TempDir(), "cat.png")))
}

// TestWriteToFileAtPathReplacesTheDestinationOnlyWhenTheBodyEnds pins the atomic write. A body that
// ends replaces the file at path, owner-only in mode, with no temporary file left beside it, and a
// body that fails part way leaves the file as it was with no temporary file beside it either.
func TestWriteToFileAtPathReplacesTheDestinationOnlyWhenTheBodyEnds(t *testing.T) {
	testCases := []struct {
		name    string
		serve   func(*testing.T) http.HandlerFunc
		want    string
		wantErr error
	}{
		{
			name:  "a body that ends",
			serve: func(t *testing.T) http.HandlerFunc { return serveFile(t, "the whole file") },
			want:  "the whole file",
		},
		{name: "a body that fails part way", serve: serveShort, want: "old", wantErr: io.ErrUnexpectedEOF},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			directory := openTemporaryDirectory(t)
			if err := directory.WriteFile("cat.png", []byte("old"), 0o600); err != nil {
				t.Fatalf("writing the old file: %v", err)
			}
			result, err := clientFor(t, testCase.serve(t)).From("avatars").DownloadStream(t.Context(), "cat.png")
			if err != nil {
				t.Fatalf("DownloadStream: %v", err)
			}
			if err = result.WriteToFileAtPath(filepath.Join(directory.Name(), "cat.png")); !errors.Is(err, testCase.wantErr) {
				t.Fatalf("WriteToFileAtPath: %v, want %v", err, testCase.wantErr)
			}
			assertDirectoryHolds(t, directory, "cat.png", testCase.want)
			info, err := directory.Stat("cat.png")
			if err != nil {
				t.Fatalf("Stat: %v", err)
			}
			if testCase.wantErr == nil && runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
				t.Errorf("the file's mode is %v, want owner-only", info.Mode().Perm())
			}
		})
	}
}

// TestWriteToFileAtPathDoesNotCreateTheDirectory pins that a directory that does not exist fails
// the write with fs.ErrNotExist wrapped and is left missing.
func TestWriteToFileAtPathDoesNotCreateTheDirectory(t *testing.T) {
	result := openWholeFileStream(t)
	missing := filepath.Join(t.TempDir(), "missing")
	if err := result.WriteToFileAtPath(filepath.Join(missing, "cat.png")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("WriteToFileAtPath: %v, want fs.ErrNotExist wrapped", err)
	}
	if _, err := os.Stat(missing); !errors.Is(err, fs.ErrNotExist) {
		t.Error("the directory was created, want it left missing")
	}
}

// openWholeFileStream opens a stream of the fourteen bytes of "the whole file" from a stand-in
// service, for the tests of how a result hands its body over.
func openWholeFileStream(t *testing.T) *storage.DownloadStreamResult {
	t.Helper()
	result, err := clientFor(t, serveFile(t, "the whole file")).From("avatars").DownloadStream(t.Context(), "cat.png")
	if err != nil {
		t.Fatalf("DownloadStream: %v", err)
	}
	return result
}

// assertWriteToRefused asserts that a WriteTo of result is refused with ErrBodyConsumed, counting
// and writing nothing.
func assertWriteToRefused(t *testing.T, result *storage.DownloadStreamResult) {
	t.Helper()
	var sink bytes.Buffer
	written, err := result.WriteTo(&sink)
	if !errors.Is(err, storage.ErrBodyConsumed) || written != 0 || sink.Len() != 0 {
		t.Errorf("WriteTo = (%d, %v) with %q written, want (0, ErrBodyConsumed) and nothing", written, err, sink.String())
	}
}

// soleWinner asserts that exactly one of outcomes, the answers of calls made at once, is nil and
// that the rest are ErrBodyConsumed, and returns the index of the one, failing the test outright
// when there is none.
func soleWinner(t *testing.T, outcomes []error) int {
	t.Helper()
	winner := -1
	for i, outcome := range outcomes {
		switch {
		case outcome == nil && winner < 0:
			winner = i
		case outcome == nil:
			t.Errorf("calls %d and %d both wrote, want exactly one", winner, i)
		case !errors.Is(outcome, storage.ErrBodyConsumed):
			t.Errorf("call %d: %v, want ErrBodyConsumed", i, outcome)
		}
	}
	if winner < 0 {
		t.Fatal("no call wrote, want exactly one")
	}
	return winner
}

// TestWriteToRefusesASecondCall pins that WriteTo writes the whole body and counts it, and that a
// second call returns ErrBodyConsumed with nothing written.
func TestWriteToRefusesASecondCall(t *testing.T) {
	result := openWholeFileStream(t)
	var sink bytes.Buffer
	written, err := result.WriteTo(&sink)
	if err != nil || written != 14 || sink.String() != "the whole file" {
		t.Fatalf("WriteTo = (%d, %v) with %q written, want (14, nil) and the whole file", written, err, sink.String())
	}
	assertWriteToRefused(t, result)
}

// TestWriteToRefusesACallAfterOneWhoseSinkFailed pins that a WriteTo whose sink fails returns the
// sink's error wrapped with nothing counted, and takes the body, so a second call returns
// ErrBodyConsumed.
func TestWriteToRefusesACallAfterOneWhoseSinkFailed(t *testing.T) {
	result := openWholeFileStream(t)
	if written, err := result.WriteTo(brokenWriter{}); !errors.Is(err, errBrokenSink) || written != 0 {
		t.Fatalf("WriteTo = (%d, %v), want (0, errBrokenSink wrapped)", written, err)
	}
	assertWriteToRefused(t, result)
}

// TestWriteToRefusesACallAfterBody pins that a WriteTo after Body has handed the body over returns
// ErrBodyConsumed and leaves the body open, so the caller reads the rest of it.
func TestWriteToRefusesACallAfterBody(t *testing.T) {
	result := openWholeFileStream(t)
	head := make([]byte, 4)
	if _, err := io.ReadFull(result.Body(), head); err != nil {
		t.Fatalf("reading the head of the body: %v", err)
	}
	assertWriteToRefused(t, result)
	rest, err := io.ReadAll(result.Body())
	if err = errors.Join(err, result.Body().Close()); err != nil {
		t.Fatalf("reading the rest of the body: %v", err)
	}
	if string(head)+string(rest) != "the whole file" {
		t.Errorf("the body yielded %q then %q, want the whole file", head, rest)
	}
}

// TestWriteToAdmitsOneOfCallsMadeAtOnce pins that of WriteTo calls made at once exactly one writes
// the whole body and the rest return ErrBodyConsumed with nothing written, under the race detector.
func TestWriteToAdmitsOneOfCallsMadeAtOnce(t *testing.T) {
	result := openWholeFileStream(t)
	const callers = 8
	sinks := make([]bytes.Buffer, callers)
	outcomes := make([]error, callers)
	var group sync.WaitGroup
	for i := range callers {
		group.Go(func() {
			_, outcomes[i] = result.WriteTo(&sinks[i])
		})
	}
	group.Wait()
	winner := soleWinner(t, outcomes)
	for i := range sinks {
		switch {
		case i == winner && sinks[i].String() != "the whole file":
			t.Errorf("call %d wrote %q, want the whole file", i, sinks[i].String())
		case i != winner && sinks[i].Len() != 0:
			t.Errorf("call %d wrote %q, want nothing", i, sinks[i].String())
		}
	}
}

// TestBodyAfterWriteToIsClosed pins that Body after a WriteTo returns the body that call closed,
// whose reads fail.
func TestBodyAfterWriteToIsClosed(t *testing.T) {
	result := openWholeFileStream(t)
	if _, err := result.WriteTo(io.Discard); err != nil {
		t.Fatalf("WriteTo: %v", err)
	}
	if content, err := io.ReadAll(result.Body()); err == nil {
		t.Errorf("a read of Body after WriteTo yielded %q and no error, want a failure on the closed body", content)
	}
}

// TestWriteToFileAtPathRefusesACallAfterWriteTo pins that WriteToFileAtPath after a WriteTo returns
// ErrBodyConsumed with no file created, temporary or final.
func TestWriteToFileAtPathRefusesACallAfterWriteTo(t *testing.T) {
	directory := openTemporaryDirectory(t)
	result := openWholeFileStream(t)
	if _, err := result.WriteTo(io.Discard); err != nil {
		t.Fatalf("WriteTo: %v", err)
	}
	if err := result.WriteToFileAtPath(filepath.Join(directory.Name(), "cat.png")); !errors.Is(err, storage.ErrBodyConsumed) {
		t.Errorf("WriteToFileAtPath after WriteTo: %v, want ErrBodyConsumed", err)
	}
	entries, err := fs.ReadDir(directory.FS(), ".")
	if err != nil {
		t.Fatalf("listing the directory: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("the directory holds %d entries, want none", len(entries))
	}
}

// TestWriteToFileAtPathAdmitsOneOfCallsMadeAtOnce pins that of WriteToFileAtPath calls made at once
// exactly one writes its file and the rest return ErrBodyConsumed, leaving no temporary file.
func TestWriteToFileAtPathAdmitsOneOfCallsMadeAtOnce(t *testing.T) {
	directory := openTemporaryDirectory(t)
	result := openWholeFileStream(t)
	const callers = 8
	outcomes := make([]error, callers)
	var group sync.WaitGroup
	for i := range callers {
		group.Go(func() {
			outcomes[i] = result.WriteToFileAtPath(filepath.Join(directory.Name(), strconv.Itoa(i)+".png"))
		})
	}
	group.Wait()
	winner := soleWinner(t, outcomes)
	assertDirectoryHolds(t, directory, strconv.Itoa(winner)+".png", "the whole file")
}
