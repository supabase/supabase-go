package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/supabase/supabase-go/auth/internal/cache"
	"github.com/supabase/supabase-go/auth/internal/key"
	"github.com/supabase/supabase-go/auth/internal/token"
	"github.com/supabase/supabase-go/core"
	"github.com/supabase/supabase-go/core/configuration"
)

// notBeforeSkewAllowance is how far ahead of the local clock the nbf claim of a token
// [Client.GetClaims] verifies locally may be, so that a local clock running behind the Auth
// server's does not fail a newly issued token.
const notBeforeSkewAllowance = 60 * time.Second

// Client verifies end-user JWTs, fetches and updates user profiles and registers and signs users in
// for one Supabase project, and a Client constructed with a secret API key also administers the
// project's users through [Client.Admin]. Construct a standalone client with [New], or build one on
// a shared [configuration.Configuration] with [NewFromConfiguration]. A Client caches the project's
// signing keys internally, so construct one Client per project and reuse it rather than
// constructing per request. A Client holds no user's state and is safe for concurrent use by
// multiple goroutines.
//
// A Client authenticates with the project API key alone and holds no signing-key secrets. It never
// starts background work and owns no resources that need releasing.
//
// A Client sends each request once, the refresh of a [Session] excepted, and
// [configuration.WithRetry] has no effect on it.
type Client struct {
	httpClient configuration.HTTPClient
	baseURL    *url.URL
	keys       *cache.Cache
	logger     *slog.Logger
	now        func() time.Time
}

// New constructs a standalone Auth [Client] for the given project URL and API key. The apiKey may
// be any Supabase project API key, publishable or secret.
//
// It returns the sentinel errors documented by [configuration.New] when projectURL or apiKey are
// unusable. See [configuration.WithHTTPClient], [configuration.WithHeader] and
// [configuration.WithLogger] for the available options.
func New(projectURL, apiKey string, options ...configuration.Option) (*Client, error) {
	projectConfiguration, err := configuration.New(core.ModulePathAuth, projectURL, apiKey, options...)
	if err != nil {
		return nil, err
	}
	return NewFromConfiguration(projectConfiguration), nil
}

// NewFromConfiguration constructs an Auth [Client] from the shared [configuration.Configuration].
func NewFromConfiguration(projectConfiguration *configuration.Configuration) *Client {
	httpClient := projectConfiguration.HTTPClient()
	baseURL := projectConfiguration.BaseURL().JoinPath("auth", "v1")
	return &Client{
		httpClient: httpClient,
		baseURL:    baseURL,
		keys:       cache.NewCache(jwkSetFetch(httpClient, baseURL.JoinPath(".well-known", "jwks.json"))),
		logger:     projectConfiguration.Logger(),
		now:        time.Now,
	}
}

// jwkSetFetch builds the [cache.FetchFunc] the key cache pulls the project's JWK Set through: one
// GET of the discovery endpoint, with every failure shaped by this package's error model so the
// cache propagates consumer-ready errors verbatim.
func jwkSetFetch(httpClient configuration.HTTPClient, endpoint *url.URL) cache.FetchFunc {
	return func(ctx context.Context) ([]key.Key, error) {
		body, err := send(ctx, httpClient, http.MethodGet, endpoint, nil, "")
		if err != nil {
			return nil, err
		}

		keys, err := key.ParseSet(body)
		if err != nil {
			return nil, fmt.Errorf("auth: parsing JWK Set: %w", err)
		}
		return keys, nil
	}
}

// GetClaims verifies jwt and answers one [GetClaimsResult] carrying its claims together with the
// token's decoded header and raw signature bytes. A token signed with one of the project's
// asymmetric signing keys (ES256, ES384, ES512, RS256 or EdDSA) is verified locally against the
// project's published key set, fetched from the /.well-known/jwks.json discovery endpoint and
// cached for ten minutes; a token the key set cannot verify locally - one signed with the legacy
// shared secret, carrying an unrecognized key id or matched to a key this client cannot verify
// with - is verified by the Auth server instead, exactly as [Client.GetUser] verifies. Claims are
// returned only after one of those verifications succeeds, with the [JWTHeader] and signature
// describing the token envelope on both routes.
//
// Verification establishes authenticity - the token was signed for this project, has not expired
// and is not presented before its nbf claim allows - not authorization. Policy over claim values
// such as audience, issuer or role stays with the program calling GetClaims, decided on the
// verified [Claims] through its accessors, because those values vary legitimately per deployment.
// The audience is configurable and third-party auth providers change the issuer, so no fixed check
// here would fit every program's needs.
//
// With the Supabase project's [OAuth server] on, that server also issues tokens to OAuth clients
// (applications, third-party or the project's own) that a user has approved to act on their behalf.
// Such a token carries the same role and audience as one from a direct sign-in to the project and
// verifies here the same way. It names the OAuth client in its client_id claim (see
// [token security]), which [Claims.CustomClaim] reads. A token from a direct sign-in has no
// client_id claim. Which OAuth clients, if any, to accept a token from is up to the calling program
// to decide in its implementation.
//
// Local verification does not consult the token's session, so a locally verified token passes until
// it expires, even after the user signs out. It trusts each key in the cached copy of the key set
// until that copy is next fetched. A token signed with a key the project revokes therefore passes
// for up to ten minutes after the revocation. The endpoint that serves the set is itself cached at
// the edge, which adds a window of its own, as the [signing keys] guide describes. A new [Client]
// starts with no cached copy. Where a decision must reflect the session still being live or a key
// revoked since the last fetch, use [Client.GetUser], which the Auth server answers against its
// current keys.
//
// Returned sentinel errors:
//   - [ErrMissingJWT] when jwt is empty.
//   - [ErrMalformedJWT] when jwt is not a three-part base64url JWT carrying a JSON header and JSON
//     claims.
//   - [ErrExpiredJWT] when the exp claim is absent or in the past.
//   - [ErrNotYetValidJWT] when a locally verified token's nbf claim is more than 60 seconds ahead
//     of the local clock, an allowance for clock skew.
//   - [ErrInvalidSignature] when local signature verification fails, or the token's header names an
//     algorithm other than its key's.
//
// A server-verified rejection, such as that of a token presented before its nbf claim, surfaces as
// [*Error] with the Auth server's response, and a JWK Set discovery failure is returned wrapped.
//
// [OAuth server]: https://supabase.com/docs/guides/auth/oauth-server
// [token security]: https://supabase.com/docs/guides/auth/oauth-server/token-security
// [signing keys]: https://supabase.com/docs/guides/auth/signing-keys#public-key-discovery-and-caching
func (c *Client) GetClaims(ctx context.Context, jwt string) (*GetClaimsResult, error) {
	if jwt == "" {
		return nil, ErrMissingJWT
	}

	decoded, err := token.Decode(jwt)
	if err != nil {
		return nil, ErrMalformedJWT
	}
	claims, err := decoded.Claims()
	if err != nil {
		return nil, ErrMalformedJWT
	}
	if claims.ExpiresAt().IsZero() || !claims.ExpiresAt().After(c.now()) {
		return nil, ErrExpiredJWT
	}
	header := JWTHeader{inner: decoded.Header()}
	result := &GetClaimsResult{claims: &Claims{inner: claims}, header: header, signature: decoded.Signature()}

	// A token the local key set cannot verify - the legacy shared secret (an HS* or absent alg) or
	// one without a key id - is verified by the Auth server, which trusts the returned claims only
	// when it answers 200.
	if !key.Supported(header.Algorithm()) || header.KeyID() == "" {
		return c.verifyOnServer(ctx, jwt, result)
	}

	signingKey, found, err := c.keys.Key(ctx, header.KeyID(), c.now())
	if err != nil {
		return nil, err
	}
	// A key id absent from the published set - a token from outside the project, or a key the
	// server knows but the discovery endpoint has not yet advertised - defers to server
	// verification rather than failing locally.
	if !found {
		return c.verifyOnServer(ctx, jwt, result)
	}

	// A key this client cannot verify with - an algorithm or curve it lacks, or material that does
	// not import - defers to the server too, the authority on what it signs with.
	switch err := signingKey.Verify(header.Algorithm(), decoded.SigningInput(), decoded.Signature()); {
	case errors.Is(err, key.ErrUnusable):
		return c.verifyOnServer(ctx, jwt, result)
	case err != nil:
		return nil, ErrInvalidSignature
	}

	// The nbf claim is checked on this route alone, once the signature has verified. The Auth
	// server checks the claim of a token it verifies.
	if claims.NotBefore().After(c.now().Add(notBeforeSkewAllowance)) {
		return nil, ErrNotYetValidJWT
	}
	return result, nil
}

// verifyOnServer returns result once the Auth server accepts jwt, as [Client.GetUser] verifies it,
// and the server's rejection otherwise.
func (c *Client) verifyOnServer(ctx context.Context, jwt string, result *GetClaimsResult) (*GetClaimsResult, error) {
	if _, err := c.GetUser(ctx, jwt); err != nil {
		return nil, err
	}
	return result, nil
}

// GetClaimsResult is [Client.GetClaims]'s answer: the verified claims and the [JWTHeader] and
// signature describing the token envelope.
type GetClaimsResult struct {
	claims    *Claims
	header    JWTHeader
	signature []byte
}

// Claims returns the verified claims.
func (r *GetClaimsResult) Claims() *Claims { return r.claims }

// Header returns the token's decoded header.
func (r *GetClaimsResult) Header() JWTHeader { return r.header }

// Signature returns the token's raw signature bytes. The result is a copy the caller may retain and
// modify freely.
func (r *GetClaimsResult) Signature() []byte { return slices.Clone(r.signature) }

// GetUser fetches the profile of the user jwt authenticates from the Auth server, which verifies
// the token as part of serving the request. Every call is a server round trip: prefer
// [Client.GetClaims] on request paths that only need verified claims. An empty jwt returns
// [ErrMissingJWT], and a token the server rejects surfaces as [*Error] with the server's response.
//
// The server also rejects an unexpired token whose session no longer exists, after sign-out for
// example, or whose user no longer exists or is banned.
func (c *Client) GetUser(ctx context.Context, jwt string) (*GetUserResult, error) {
	if jwt == "" {
		return nil, ErrMissingJWT
	}

	body, err := send(ctx, c.httpClient, http.MethodGet, c.baseURL.JoinPath("user"), nil, jwt)
	if err != nil {
		return nil, err
	}
	user, err := parseUser(body)
	if err != nil {
		return nil, err
	}
	return &GetUserResult{user: user}, nil
}
