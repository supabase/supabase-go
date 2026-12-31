// Package exchange sends Storage requests. [Client.Do] builds one request to a route under the
// Storage base URL, attaches the end-user token the attached resolver supplies and returns the
// response as the transport delivered it, whatever its status code, with its body open. A completed
// exchange is never an error here, so the caller shapes user-facing failures from the response it
// receives.
package exchange

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"github.com/supabase/supabase-go/core/configuration"
)

// TokenResolver returns the end-user access token an exchange sends as the credentials of the
// Bearer authentication scheme on the Authorization header. [Client.Do] calls it once, before the
// request is sent, propagating its error verbatim as the exchange's failure. The token is sent as
// returned, even when empty.
type TokenResolver func(ctx context.Context) (string, error)

// Client carries the context every exchange shares - the transport, the base URL and the token
// resolver - and sends one request per [Client.Do] call. A Client is an immutable value.
// [Client.WithTokenResolver] returns an altered copy that shares the underlying transport, so a
// copy derived for one user leaves its source untouched. Construct with [New].
type Client struct {
	transport    configuration.HTTPClient
	baseURL      url.URL
	resolveToken TokenResolver
}

// New constructs a [Client] sending every request through transport to a route under baseURL.
func New(transport configuration.HTTPClient, baseURL url.URL) Client {
	return Client{transport: transport, baseURL: baseURL}
}

// WithTokenResolver returns a copy of this Client that resolves an end-user access token through
// resolve for every exchange. A nil resolve sends no Authorization header.
func (c Client) WithTokenResolver(resolve TokenResolver) Client {
	c.resolveToken = resolve
	return c
}

// Request is one request to send: the HTTP method, the route under the base URL with its segments
// already percent-encoded, such as "bucket/my%20files", the body, nil for a bodiless request, the
// length the request declares for the body, zero to leave that to what the body's type tells
// net/http, and the headers the request carries beyond the credentials, nil for none.
type Request struct {
	Method        string
	EscapedRoute  string
	Body          io.Reader
	ContentLength int64
	Header        http.Header
}

// Do sends request and returns the response with its body open, which the caller closes. A failed
// token resolution, a request that cannot be built and a request that gets no answer return as
// errors, while any answer is a response, its status code untouched.
func (c Client) Do(ctx context.Context, request Request) (*http.Response, error) {
	// authorization is the Authorization header's value, empty only when no resolver is attached.
	var authorization string
	if c.resolveToken != nil {
		token, err := c.resolveToken(ctx)
		if err != nil {
			return nil, err
		}
		authorization = "Bearer " + token
	}

	// The route is appended as text rather than through JoinPath, which would clean the path and so
	// drop an empty segment the caller means to send.
	httpRequest, err := http.NewRequestWithContext(
		ctx, request.Method, c.baseURL.String()+"/"+request.EscapedRoute, request.Body)
	if err != nil {
		return nil, fmt.Errorf("storage: building request: %w", err)
	}
	if request.ContentLength > 0 {
		httpRequest.ContentLength = request.ContentLength
	}
	for name, values := range request.Header {
		for _, value := range values {
			httpRequest.Header.Add(name, value)
		}
	}
	if authorization != "" {
		httpRequest.Header.Set("Authorization", authorization)
	}

	response, err := c.transport.Do(httpRequest)
	if err != nil {
		return nil, fmt.Errorf("storage: executing request: %w", err)
	}
	return response, nil
}
