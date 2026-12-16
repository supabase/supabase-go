// Package exchange executes PostgREST requests: [Client.Do] runs the exchange loop for one built
// request, assembling headers, retrying transient failures within the automatic-retry contract and
// renewing a rejected access token through the attached resolver, then reports the final response's
// status and body verbatim as a [Result]. A completed exchange is never an error here, whatever its
// status code, so the caller shapes user-facing failures from the Result it receives.
package exchange

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/supabase/supabase-go/core/configuration"
	"github.com/supabase/supabase-go/postgrest/internal/request"
)

// TokenResolver returns the end-user access token an exchange sends as the credentials of the
// Bearer authentication scheme on the Authorization header. [Client.Do] calls it before the first
// attempt and again after the server rejects a sent token with HTTP 401, propagating its error
// verbatim as the exchange's failure. The token is sent as returned, even when empty.
type TokenResolver func(ctx context.Context) (string, error)

// Client carries the context every exchange shares - the transport, base URL, automatic-retry
// default, schema, Accept value, representation preference, token resolver and how to wait before a
// retry - and sends one built request per [Client.Do] call. A Client is an immutable value: the
// With methods return altered copies that share the underlying transport, so a copy derived for one
// call leaves its source untouched. Construct with [New].
type Client struct {
	transport      configuration.HTTPClient
	baseURL        url.URL
	retry          bool
	schema         string
	accept         string
	representation bool
	resolveToken   TokenResolver
	sleep          func(ctx context.Context, duration time.Duration) error
	random         func() float64
}

// New constructs a [Client] sending every request through transport to a path under baseURL, with
// automatic retries on by default when retry is true and an Accept header of application/json until
// [Client.WithAccept] replaces it.
//
// The Client waits on a timer before each retry and scales each backoff by a random number from
// [rand.Float64]. That number only spreads out the retries of many clients over time, so it needs
// no cryptographic source.
func New(transport configuration.HTTPClient, baseURL url.URL, retry bool) Client {
	return Client{
		transport: transport,
		baseURL:   baseURL,
		retry:     retry,
		accept:    "application/json",
		sleep:     timerSleep,
		random:    rand.Float64,
	}
}

// WithTokenResolver returns a copy of this Client that resolves an end-user access token through
// resolve for every exchange. A nil resolve sends no Authorization header.
func (c Client) WithTokenResolver(resolve TokenResolver) Client {
	c.resolveToken = resolve
	return c
}

// WithSchema returns a copy of this Client that names schema on the profile header PostgREST reads
// for each request's method: Accept-Profile on GET and HEAD, Content-Profile otherwise. An empty
// schema sends no profile header.
func (c Client) WithSchema(schema string) Client {
	c.schema = schema
	return c
}

// WithRetry returns a copy of this Client with automatic retries forced on or off, replacing the
// construction-time default.
func (c Client) WithRetry(enabled bool) Client {
	c.retry = enabled
	return c
}

// WithRetrySleep returns a copy of this Client that waits before each retry by calling sleep. It
// exists only for tests, so that their retries take no time. A Client made without calling this
// method waits on the timer that [New] sets.
func (c Client) WithRetrySleep(sleep func(ctx context.Context, duration time.Duration) error) Client {
	c.sleep = sleep
	return c
}

// WithRetryRandom returns a copy of this Client that calls random for the number that scales each
// backoff. It exists only for tests, so that they can predict each backoff. A Client made without
// calling this method takes that number from [rand.Float64], which [New] sets.
//
// random must return a number from 0 to 1.
func (c Client) WithRetryRandom(random func() float64) Client {
	c.random = random
	return c
}

// WithAccept returns a copy of this Client sending value as the Accept header of every request.
func (c Client) WithAccept(value string) Client {
	c.accept = value
	return c
}

// WithRepresentation returns a copy of this Client that asks a write to return the rows it affects,
// adding Prefer: return=representation when the request's method is not GET or HEAD.
func (c Client) WithRepresentation() Client {
	c.representation = true
	return c
}

// Result is a completed exchange: the final response, read in full, whatever its status code. Do
// returns it to the caller, which owns it outright.
type Result struct {
	// StatusCode is the HTTP status code of the final response.
	StatusCode int

	// Body is the response body, read in full.
	Body []byte

	// ContentRange is the final response's Content-Range header value, empty when the server sent
	// none.
	ContentRange string
}

// Do sends the request and returns the completed exchange's [Result]. Failures - a request that
// cannot be built, an unreachable server after any retries, a response body that cannot be read in
// full or closed, a failed token resolution - return as errors, while any completed exchange is a
// Result, its status code untouched.
func (c Client) Do(ctx context.Context, r request.Request) (Result, error) {
	// authorization is the Authorization header's value, empty only when no resolver is attached.
	var authorization string
	if c.resolveToken != nil {
		token, err := c.resolveToken(ctx)
		if err != nil {
			return Result{}, err
		}
		authorization = "Bearer " + token
	}

	retryable := c.retry && retryableMethods[r.Method()]

	for attempt := 0; ; attempt++ {
		httpRequest, err := r.HTTPRequest(ctx, &c.baseURL)
		if err != nil {
			return Result{}, fmt.Errorf("postgrest: building request: %w", err)
		}

		if authorization != "" {
			httpRequest.Header.Set("Authorization", authorization)
		}
		httpRequest.Header.Set("Accept", c.accept)

		// The schema-selection profile header: PostgREST reads Accept-Profile on GET and HEAD and
		// Content-Profile on every other method.
		if c.schema != "" {
			if httpRequest.Method == http.MethodGet || httpRequest.Method == http.MethodHead {
				httpRequest.Header.Set("Accept-Profile", c.schema)
			} else {
				httpRequest.Header.Set("Content-Profile", c.schema)
			}
		}

		// The Prefer header is composed here, the single place it is set: the builder's own
		// preference (an upsert's resolution) followed by the representation this exchange asks
		// for. Appending keeps both as separate field-lines the server reads as one comma-separated
		// list per RFC 7240.
		if preference := r.Preference(); preference != "" {
			httpRequest.Header.Add("Prefer", preference)
		}
		if c.representation &&
			httpRequest.Method != http.MethodGet && httpRequest.Method != http.MethodHead {
			httpRequest.Header.Add("Prefer", "return=representation")
		}

		if attempt > 0 {
			httpRequest.Header.Set("X-Retry-Count", strconv.Itoa(attempt))
		}

		httpResponse, err := c.transport.Do(httpRequest)
		if err != nil {
			if !retryable || attempt >= MaximumRetries || ctx.Err() != nil {
				return Result{}, fmt.Errorf("postgrest: executing request: %w", err)
			}
			if c.sleep(ctx, backoff(attempt, c.random())) == nil {
				continue
			}
			return Result{}, fmt.Errorf("postgrest: executing request: %w", ctx.Err())
		}

		if retryable && attempt < MaximumRetries && retryableStatusCodes[httpResponse.StatusCode] {
			// When retryDelay rules out a retry, this response is read and returned below like any
			// other.
			retryAfter := httpResponse.Header.Get("Retry-After")
			if delay, retry := retryDelay(attempt, retryAfter, time.Now(), c.random()); retry {
				if err = readBody(io.Discard, httpResponse); err != nil {
					return Result{}, err
				}
				if c.sleep(ctx, delay) == nil {
					continue
				}
				return Result{}, fmt.Errorf("postgrest: executing request: %w", ctx.Err())
			}
		}

		var responseBody bytes.Buffer
		if err = readBody(&responseBody, httpResponse); err != nil {
			return Result{}, err
		}

		// A server rejection of the sent token (HTTP 401) re-asks the resolver and re-sends
		// immediately with whatever it returns: no backoff, no token comparison, any HTTP method,
		// spending from the same per-call budget as a transient retry. The resolver gate is true
		// only when a resolver-supplied token went out on this attempt, so an API-key-only
		// exchange's 401 surfaces untouched below.
		if httpResponse.StatusCode == http.StatusUnauthorized &&
			c.resolveToken != nil && attempt < MaximumRetries {
			renewed, err := c.resolveToken(ctx)
			if err != nil {
				return Result{}, err
			}
			authorization = "Bearer " + renewed
			continue
		}

		return Result{
			StatusCode:   httpResponse.StatusCode,
			Body:         responseBody.Bytes(),
			ContentRange: httpResponse.Header.Get("Content-Range"),
		}, nil
	}
}

// readBody copies the response's body to destination and closes it, even when a read panics. It
// fails when the copy or the close fails.
func readBody(destination io.Writer, response *http.Response) (err error) {
	defer func() {
		if err = errors.Join(err, response.Body.Close()); err != nil {
			err = fmt.Errorf("postgrest: reading response: %w", err)
		}
	}()
	_, err = io.Copy(destination, response.Body)
	return err
}

// MaximumRetries is how many times one exchange is re-sent after its first attempt fails in a
// retryable way.
const MaximumRetries = 3

// retryableMethods holds the HTTP methods whose requests are safe to repeat and so may be retried
// automatically.
var retryableMethods = map[string]bool{
	http.MethodGet:  true,
	http.MethodHead: true,
}

// retryableStatusCodes holds the response statuses treated as transient: 503, sent while the
// service cannot reach or is rebuilding its view of the database, and 520, sent by fronting
// infrastructure for a transient origin failure.
var retryableStatusCodes = map[int]bool{
	http.StatusServiceUnavailable: true,
	520:                           true,
}

// maximumRetryAfter is the longest wait a Retry-After header can ask for and still be honored.
const maximumRetryAfter = 30 * time.Second

// retryDelay returns the wait before a failed attempt is retried, and false when it must not be
// retried. attempt is the number of the failed attempt, counting from 0, and retryAfterHeader is
// the Retry-After value of its response, empty when it has none. The wait depends on that value:
//   - from one second to maximumRetryAfter, as a number of seconds or as an HTTP date measured from
//     now: that wait exactly
//   - longer than maximumRetryAfter: no wait, and false
//   - anything else, such as no value, zero or a date already passed: the backoff for attempt and
//     random
func retryDelay(attempt int, retryAfterHeader string, now time.Time, random float64) (time.Duration, bool) {
	if requested, ok := parseRetryAfter(retryAfterHeader, now); ok {
		if requested > maximumRetryAfter {
			return 0, false
		}
		if requested >= time.Second {
			return requested, true
		}
	}
	return backoff(attempt, random), true
}

// backoff returns a wait whose upper limit doubles with each failed attempt. attempt is the number
// of the failed attempt, counting from 0. The wait is random, a number from 0 to 1, times 2^attempt
// seconds. So it is at most 1s after the first attempt, 2s after the second and 4s after the third.
func backoff(attempt int, random float64) time.Duration {
	return time.Duration(random * float64(time.Second<<attempt))
}

// parseRetryAfter returns the wait a Retry-After header value asks for, measured from now, and
// false when the value is neither a number of seconds in digits only nor an HTTP date. A date
// already passed gives a negative wait. A number of seconds too large for a time.Duration gives the
// largest whole number of seconds one can hold, so that it never wraps around to a short wait.
func parseRetryAfter(value string, now time.Time) (time.Duration, bool) {
	value = strings.TrimSpace(value)
	if value != "" && strings.TrimLeft(value, "0123456789") == "" {
		seconds, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			// The value is digits only, so ParseInt fails only when the number overflows an int64.
			seconds = math.MaxInt64
		}
		return time.Duration(min(seconds, int64(math.MaxInt64/time.Second))) * time.Second, true
	}
	if date, err := http.ParseTime(value); err == nil {
		return date.Sub(now), true
	}
	return 0, false
}

// timerSleep waits for duration on a timer.
func timerSleep(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
