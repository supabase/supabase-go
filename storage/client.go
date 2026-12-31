package storage

import (
	"context"
	"fmt"

	"github.com/supabase/supabase-go/core"
	"github.com/supabase/supabase-go/core/configuration"
	"github.com/supabase/supabase-go/storage/internal/exchange"
)

// Client reads and manages the project's Storage buckets and, through the [Bucket] that
// [Client.From] returns, uploads and downloads their files, owning the pooled HTTP client and
// project base URL that every request shares. Construct a standalone client with [New], or build
// one on a shared [configuration.Configuration] with [NewFromConfiguration]. A Client is safe for
// concurrent use by multiple goroutines.
//
// A Client sends each request once, whatever [configuration.WithRetry] says.
//
// A Client authenticates with the project API key alone, so the Storage service applies the Row
// Level Security policies of the role that key carries. [Client.WithAccessTokenProvider] derives a
// copy that also acts for one signed-in end user.
type Client struct {
	exchange exchange.Client
}

// New constructs a standalone Storage [Client] for the given project URL and API key.
//
// The apiKey may be any Supabase project API key. Pass the publishable key for access governed by
// Row Level Security, attaching end-user tokens via [Client.WithAccessTokenProvider] so requests
// run as that user, or the secret key for privileged access that bypasses Row Level Security. See
// https://supabase.com/docs/guides/getting-started/api-keys for the key types.
//
// It returns the sentinel errors documented by [configuration.New] when projectURL or apiKey are
// unusable. See [configuration.WithHTTPClient], [configuration.WithHeader] and
// [configuration.WithLogger] for the available options.
func New(projectURL, apiKey string, options ...configuration.Option) (*Client, error) {
	projectConfiguration, err := configuration.New(core.ModulePathStorage, projectURL, apiKey, options...)
	if err != nil {
		return nil, err
	}
	return NewFromConfiguration(projectConfiguration), nil
}

// NewFromConfiguration constructs a Storage [Client] from the shared [configuration.Configuration].
// The Storage endpoints live under the project's /storage/v1 path, derived from
// [configuration.Configuration.BaseURL], and requests carry the authentication and global headers
// configured on [configuration.Configuration.HTTPClient].
func NewFromConfiguration(projectConfiguration *configuration.Configuration) *Client {
	return &Client{exchange: exchange.New(
		projectConfiguration.HTTPClient(),
		*projectConfiguration.BaseURL().JoinPath("storage", "v1"),
	)}
}

// WithAccessTokenProvider returns a copy of this client that sends every request as a signed-in end
// user, resolving the user's access token through provider once per call and sending it as the
// credentials of the Bearer authentication scheme on the Authorization header, so the Storage
// service applies that user's Row Level Security policies. The receiver is unchanged and the copy
// shares its HTTP connection pool, so one base client serves many users through independent derived
// copies, each safe for concurrent use by multiple goroutines. The project API key continues to
// travel on the apikey header. A token the service rejects fails the call with the service's
// answer, an [*Error], and is never renewed or re-sent.
//
// A token the program received, such as the bearer token of an inbound HTTP request, attaches
// through [configuration.NewAccessTokenProvider]:
//
//	userClient := client.WithAccessTokenProvider(
//	    configuration.NewAccessTokenProvider(accessToken))
//
// It panics when provider is nil.
func (c *Client) WithAccessTokenProvider(provider configuration.AccessTokenProvider) *Client {
	return &Client{exchange: c.exchange.WithTokenResolver(tokenResolver(provider))}
}

// tokenResolver adapts provider into the resolver an exchange calls. A resolved token returns
// verbatim and a provider error is wrapped as a token-resolution failure. It panics when provider
// is nil.
func tokenResolver(provider configuration.AccessTokenProvider) exchange.TokenResolver {
	if provider == nil {
		panic("storage: nil access token provider")
	}
	return func(ctx context.Context) (string, error) {
		token, err := provider(ctx)
		if err != nil {
			return "", fmt.Errorf("storage: resolving access token: %w", err)
		}
		return token, nil
	}
}
