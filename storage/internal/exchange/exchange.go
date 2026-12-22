// Package exchange sends Storage requests. [Client.Do] builds one request to a route under the
// Storage base URL, attaches the end-user token the attached resolver supplies and returns the
// response as the transport delivered it, whatever its status code, with its body open. A completed
// exchange is never an error here, so the caller shapes user-facing failures from the response it
// receives.
package exchange

import (
	"context"
	"fmt"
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

// Do sends a bodiless request with method to escapedRoute, a path relative to the base URL whose
// segments are already percent-encoded, such as "bucket/my%20files", and returns the response with
// its body open, which the caller closes. A failed token resolution, a request that cannot be built
// and a request that gets no answer return as errors, while any answer is a response, its status
// code untouched.
func (c Client) Do(ctx context.Context, method, escapedRoute string) (*http.Response, error) {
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
	request, err := http.NewRequestWithContext(ctx, method, c.baseURL.String()+"/"+escapedRoute, nil)
	if err != nil {
		return nil, fmt.Errorf("storage: building request: %w", err)
	}
	if authorization != "" {
		request.Header.Set("Authorization", authorization)
	}

	response, err := c.transport.Do(request)
	if err != nil {
		return nil, fmt.Errorf("storage: executing request: %w", err)
	}
	return response, nil
}
