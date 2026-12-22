package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
)

// send executes one bodiless request with method to escapedRoute, a path under the Storage base URL
// whose segments are already percent-encoded, and returns the body of a 2xx answer, read in full. A
// non-2xx answer is shaped into [*Error]. A request that gets no answer, or whose body cannot be
// read in full and closed, fails with that failure wrapped.
func (c *Client) send(ctx context.Context, method, escapedRoute string) ([]byte, error) {
	response, err := c.exchange.Do(ctx, method, escapedRoute)
	if err != nil {
		return nil, err
	}
	body, err := readAll(response.Body)
	if err != nil {
		return nil, fmt.Errorf("storage: reading response: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, newError(response.StatusCode, body)
	}
	return body, nil
}

// readAll reads body to its end and closes it, even when a read panics. It fails when the read or
// the close fails.
func readAll(body io.ReadCloser) (content []byte, err error) {
	defer func() { err = errors.Join(err, body.Close()) }()
	return io.ReadAll(body)
}
