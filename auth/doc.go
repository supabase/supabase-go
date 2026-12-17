// Package auth is the Supabase Auth client for server-side [JWT] verification and for the sessions
// of users a Go program signs in. A [Client] verifies the end-user access tokens a backend
// receives - on the [Authorization header] of an inbound request, say - and fetches and updates the
// profile of the user a token authenticates. It also registers users and signs them in, by password
// or by one-time code, returning each one's session as a [Session].
//
// [Client.GetClaims] is the primary entry point. It returns a token's verified [Claims] - who the
// user is and how they authenticated - together with the token's decoded [JWTHeader] and signature
// bytes, having checked that signature against the project's signing keys:
//
//	result, err := client.GetClaims(ctx, token)
//	if err != nil {
//	    // reject the request
//	}
//	// result.Claims().Subject() is the verified user ID
//
// A token signed with one of the Supabase project's asymmetric [signing keys] (ES256, ES384, ES512,
// RS256 or EdDSA) is verified against a locally cached copy of the key set published at the
// project's remote /.well-known/jwks.json endpoint, which means that the most common path needs no
// further per-request round trip to the Auth server. A token the key set cannot verify locally
// (that is, one signed with the legacy shared secret, carrying an unrecognized key id or matched to
// a key this client cannot verify with) is verified by the remote Supabase Auth server (the same
// round trip [Client.GetUser] makes).
//
// Local verification works because Supabase signs tokens with an asymmetric key pair. The remote
// Supabase Auth server holds the private half and signs each access token it mints, and the project
// publishes only the public, not-secret halves at its /.well-known/jwks.json endpoint (a JWK Set as
// defined by RFC 7517).
//
// [Client.GetUser] fetches the authenticated user's current profile from the Auth server, which
// verifies the token as part of serving the request. It is a round trip every time and returns
// server-fresh data, so prefer [Client.GetClaims] on request paths that only need verified claims.
//
// The two methods carry different trust models by design. GetClaims establishes identity from the
// token itself, a snapshot taken when the token was minted. GetUser reads the authoritative profile
// as it stands now at the remote Auth server. Reach for GetUser when a decision turns on data that
// may have changed since the token was minted (for example a fresh email-confirmation state or
// updated metadata) or on the session still being live, and for GetClaims otherwise.
//
// A program that signs users in itself holds a [Session] per signed-in user, which comes from one
// of:
//   - a sign-in, by password with a SignInWithPassword method, such as
//     [Client.SignInWithPasswordByEmail], or by redeeming a one-time code with a VerifyOTP method,
//     such as [Client.VerifyOTPByEmail]
//   - a sign-up with [Client.SignUpByEmail] or [Client.SignUpByPhone], when the project confirms
//     accounts at once
//   - tokens obtained elsewhere, adopted by [Client.SessionFromTokens]
//   - the session a previous run persisted through [Session.Persist], restored by
//     [Client.SessionFromStore]
//
// A Session renews its access token on demand through [Session.AccessToken], which a Database
// client takes as its access-token provider, or ahead of expiry through [Session.AutoRefresh],
// changes its user's profile through [Session.UpdateUser], reports each change to the listeners
// [Session.AddEventListener] adds and ends with [Session.SignOut].
//
// A program that signs users in builds its Client with the project's publishable key. Registration
// and sign-in need no other key, and each Session authenticates its own calls with the user's
// access token. The secret key bypasses Row Level Security, so keep it out of any program that does
// not need [Client.Admin] or [WithForwardedFor]. A program that needs both keys builds two Clients,
// one per key.
//
// Supabase Auth counts several of its [rate limits] by IP address. A server application implemented
// in Go using this SDK that calls Supabase Auth while handling the requests it receives makes every
// call from its own address, so those calls all count against a single limit. [WithForwardedFor]
// puts the address of the inbound requestor (the "end user") on the context of the outbound
// request. Then, each call made with that context includes it in the Sb-Forwarded-For header.
// Supabase Auth counts these calls against that address when the project has
// [IP address forwarding] turned on and the Client holds the secret key.
//
// A project can turn on [CAPTCHA protection] for sign-ups, sign-ins and one-time codes. Supabase
// Auth skips that check on a request made with the secret key. A server that signs users in with
// the secret key must check each CAPTCHA response itself.
//
// [Client.Admin] is the project's administration surface - creating, fetching, updating, listing,
// inviting and deleting users, minting the action links their email flows carry, revoking their
// sessions, administering their enrolled MFA factors and managing the custom OAuth 2.0 and OIDC
// providers they sign in through, all with the project's secret API key. See [Admin] for the trust
// boundary its methods sit behind.
//
// To act on the database as the verified user afterwards, so that Row Level Security policies
// apply, attach the same token to a Database client through its access-token provider. Verify at
// the edge with this package, then let the verified token authorize the query.
//
// A Client verifies with the project API key alone and never holds signing-key secrets: local
// verification uses only the public keys the project publishes. Construct one Client per project
// and share it, since it caches those keys internally. A Client is safe for concurrent use by
// multiple goroutines.
//
// Note: The term "minted" refers to the process that the Supabase Auth server performs to create a
// JSON Web Token - that is, generating the token, cryptographically signing it and then issuing it
// to the user.
//
// [JWT]: https://supabase.com/docs/guides/auth/jwts
// [Authorization header]: https://developer.mozilla.org/en-US/docs/Web/HTTP/Reference/Headers/Authorization
// [signing keys]: https://supabase.com/docs/guides/auth/signing-keys
// [rate limits]: https://supabase.com/docs/guides/auth/rate-limits
// [IP address forwarding]: https://supabase.com/docs/guides/auth/rate-limits/ip-forwarding
// [CAPTCHA protection]: https://supabase.com/docs/guides/auth/auth-captcha
package auth
