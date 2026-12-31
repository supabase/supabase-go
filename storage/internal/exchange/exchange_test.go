package exchange_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/supabase/supabase-go/storage/internal/exchange"
)

// newClient builds an exchange that sends through the server's own client to routes under basePath.
func newClient(t *testing.T, server *httptest.Server, basePath string) exchange.Client {
	t.Helper()
	baseURL, err := url.Parse(server.URL + basePath)
	if err != nil {
		t.Fatalf("parsing the base URL: %v", err)
	}
	return exchange.New(server.Client(), *baseURL)
}

// closeBody closes response's body, failing t when the close fails.
func closeBody(t *testing.T, response *http.Response) {
	t.Helper()
	if err := response.Body.Close(); err != nil {
		t.Errorf("closing the response body: %v", err)
	}
}

// TestDoBuildsTheRouteUnderTheBase pins that a route is appended to the base URL's path as the
// encoded text it was given, so an escape the route carries reaches the wire unchanged.
func TestDoBuildsTheRouteUnderTheBase(t *testing.T) {
	paths := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, request *http.Request) {
		paths <- request.URL.EscapedPath()
	}))
	t.Cleanup(server.Close)

	response, err := newClient(t, server, "/prefix/storage/v1").Do(t.Context(),
		exchange.Request{Method: http.MethodGet, EscapedRoute: "bucket/a%21b"})
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	closeBody(t, response)
	if got, want := <-paths, "/prefix/storage/v1/bucket/a%21b"; got != want {
		t.Errorf("path = %q, want %q", got, want)
	}
}

// TestDoSendsTheBodyAndHeaders pins that a request's body and headers reach the wire as given, with
// the length of a body that can state it.
func TestDoSendsTheBodyAndHeaders(t *testing.T) {
	type seen struct {
		method, contentType, body string
		contentLength             int64
	}
	received := make(chan seen, 1)
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, request *http.Request) {
		body, err := io.ReadAll(request.Body)
		if err != nil {
			t.Errorf("reading the request body: %v", err)
		}
		received <- seen{request.Method, request.Header.Get("Content-Type"), string(body), request.ContentLength}
	}))
	t.Cleanup(server.Close)

	response, err := newClient(t, server, "/storage/v1").Do(t.Context(), exchange.Request{
		Method:       http.MethodPost,
		EscapedRoute: "bucket",
		Body:         strings.NewReader(`{"id":"avatars"}`),
		Header:       http.Header{"Content-Type": {"application/json"}},
	})
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	closeBody(t, response)
	want := seen{http.MethodPost, "application/json", `{"id":"avatars"}`, 16}
	if got := <-received; got != want {
		t.Errorf("request = %+v, want %+v", got, want)
	}
}

// TestDoDeclaresTheLengthItIsGiven pins the declared length seam. A body whose type tells net/http
// nothing is sent chunked, which the server sees as a length of -1, and the same body with a
// ContentLength on the request is sent with that length declared.
func TestDoDeclaresTheLengthItIsGiven(t *testing.T) {
	testCases := []struct {
		name          string
		contentLength int64
		want          int64
	}{
		{name: "undeclared", want: -1},
		{name: "declared", contentLength: 3, want: 3},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			received := make(chan int64, 1)
			server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, request *http.Request) {
				if _, err := io.ReadAll(request.Body); err != nil {
					t.Errorf("reading the request body: %v", err)
				}
				received <- request.ContentLength
			}))
			t.Cleanup(server.Close)

			response, err := newClient(t, server, "/storage/v1").Do(t.Context(), exchange.Request{
				Method:        http.MethodPost,
				EscapedRoute:  "object/avatars/cat.png",
				Body:          io.MultiReader(strings.NewReader("cat")),
				ContentLength: testCase.contentLength,
			})
			if err != nil {
				t.Fatalf("Do: %v", err)
			}
			closeBody(t, response)
			if got := <-received; got != testCase.want {
				t.Errorf("the server saw a content length of %d, want %d", got, testCase.want)
			}
		})
	}
}

// TestDoResolvesTheToken pins the resolver seam. An attached resolver's token rides the
// Authorization header as a Bearer credential, and an exchange with no resolver sends no
// Authorization header.
func TestDoResolvesTheToken(t *testing.T) {
	testCases := []struct {
		name    string
		resolve exchange.TokenResolver
		want    string
	}{
		{
			name:    "with a resolver",
			resolve: func(context.Context) (string, error) { return "END_USER_JWT", nil },
			want:    "Bearer END_USER_JWT",
		},
		{name: "without a resolver"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			authorizations := make(chan string, 1)
			server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, request *http.Request) {
				authorizations <- request.Header.Get("Authorization")
			}))
			t.Cleanup(server.Close)

			client := newClient(t, server, "/storage/v1").WithTokenResolver(testCase.resolve)
			response, err := client.Do(t.Context(), exchange.Request{Method: http.MethodGet, EscapedRoute: "bucket"})
			if err != nil {
				t.Fatalf("Do: %v", err)
			}
			closeBody(t, response)
			if got := <-authorizations; got != testCase.want {
				t.Errorf("Authorization = %q, want %q", got, testCase.want)
			}
		})
	}
}

// TestDoPropagatesResolverErrorsVerbatim pins that a resolver's error ends the exchange as the
// call's error, unwrapped, before any request is sent.
func TestDoPropagatesResolverErrorsVerbatim(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("the server was reached, want resolution to fail the exchange before any I/O")
	}))
	t.Cleanup(server.Close)

	sentinel := errors.New("resolution failed")
	client := newClient(t, server, "/storage/v1").WithTokenResolver(func(context.Context) (string, error) {
		return "", sentinel
	})

	response, err := client.Do(t.Context(), exchange.Request{Method: http.MethodGet, EscapedRoute: "bucket"})
	if response != nil || !errors.Is(err, sentinel) {
		t.Errorf("Do = (%v, %v), want (nil, %v)", response, err, sentinel)
	}
}

// TestDoReturnsAnAnswerOfAnyStatus pins one side of the error boundary. An answer of any status
// returns as a response with its body open.
func TestDoReturnsAnAnswerOfAnyStatus(t *testing.T) {
	const body = `{"statusCode":"404","code":"NoSuchBucket"}`
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusBadRequest)
		if _, err := io.WriteString(writer, body); err != nil {
			t.Errorf("writing the response body: %v", err)
		}
	}))
	t.Cleanup(server.Close)

	response, err := newClient(t, server, "/storage/v1").Do(t.Context(),
		exchange.Request{Method: http.MethodGet, EscapedRoute: "bucket/missing"})
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	defer closeBody(t, response)
	read, err := io.ReadAll(response.Body)
	if err != nil || response.StatusCode != http.StatusBadRequest || string(read) != body {
		t.Errorf("response = (HTTP %d, %q, %v), want (HTTP 400, %q, nil)", response.StatusCode, read, err, body)
	}
}

// TestDoWrapsARequestThatGetsNoAnswer pins the other side of the error boundary. A request that
// gets no answer returns as a wrapped error.
func TestDoWrapsARequestThatGetsNoAnswer(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	client := newClient(t, server, "/storage/v1")
	server.Close()

	response, err := client.Do(t.Context(), exchange.Request{Method: http.MethodGet, EscapedRoute: "bucket"})
	_, isURLError := errors.AsType[*url.Error](err)
	if response != nil || !isURLError || !strings.HasPrefix(err.Error(), "storage: executing request: ") {
		t.Errorf("Do = (%v, %v), want nil and a *url.Error wrapped as storage: executing request", response, err)
	}
}
