package storage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/supabase/supabase-go/storage/internal/exchange"
)

// send executes one request with method to escapedRoute, a path under the Storage base URL whose
// segments are already percent-encoded, through perform. A non-nil payload is JSON-encoded as the
// request body and a nil payload sends none.
func (c *Client) send(ctx context.Context, method, escapedRoute string, payload any) ([]byte, error) {
	request := exchange.Request{Method: method, EscapedRoute: escapedRoute}
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("storage: encoding request body: %w", err)
		}
		request.Body = bytes.NewReader(encoded)
		request.Header = http.Header{"Content-Type": {"application/json"}}
	}
	return c.perform(ctx, request)
}

// perform sends request through open and returns the body of a 2xx answer, read in full. A body
// that cannot be read in full and closed fails with that failure wrapped.
func (c *Client) perform(ctx context.Context, request exchange.Request) ([]byte, error) {
	response, err := c.open(ctx, request)
	if err != nil {
		return nil, err
	}
	body, err := readAll(response.Body)
	if err != nil {
		return nil, fmt.Errorf("storage: reading response: %w", err)
	}
	return body, nil
}

// open sends request and returns a 2xx answer as the transport delivered it, its body unread and
// open for the caller to read once and close. A non-2xx answer has its body read in full and closed
// and is shaped into [*Error], so no response is returned for it. A request that gets no answer, or
// a non-2xx answer whose body cannot be read in full and closed, fails with that failure wrapped.
func (c *Client) open(ctx context.Context, request exchange.Request) (*http.Response, error) {
	response, err := c.exchange.Do(ctx, request)
	if err != nil {
		return nil, err
	}
	if response.StatusCode >= 200 && response.StatusCode < 300 {
		return response, nil
	}
	body, err := readAll(response.Body)
	if err != nil {
		return nil, fmt.Errorf("storage: reading response: %w", err)
	}
	return nil, newError(response.StatusCode, body)
}

// readAll reads body to its end and closes it, even when a read panics. It fails when the read or
// the close fails.
func readAll(body io.ReadCloser) (content []byte, err error) {
	defer func() { err = errors.Join(err, body.Close()) }()
	return io.ReadAll(body)
}
