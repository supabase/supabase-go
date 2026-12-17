package auth

import (
	"context"
	"net/netip"
)

// forwardedForKey is the context key under which [WithForwardedFor] stores an address.
type forwardedForKey struct{}

// WithForwardedFor returns a copy of ctx that carries address. Each request that a [Client], its
// [Admin] or a [Session] sends with the returned context states address to Supabase Auth in the
// Sb-Forwarded-For header, the refresh that [Session.AccessToken] starts included. A refresh that
// concurrent calls share states the address of the call that started it.
//
// Supabase Auth counts several of its [rate limits] by IP address. A server that calls it while
// handling the requests it receives makes every call from its own address, so those calls all count
// against one limit. Supabase Auth counts a request against the address it states instead when both
// of these hold:
//   - the project has [IP address forwarding] turned on
//   - the Client holds the project's secret key
//
// A server puts the address of each request it receives on that request's context, once. Each call
// made with the context then states it:
//
//	ctx := auth.WithForwardedFor(request.Context(), address)
//	result, err := client.SignInWithPasswordByEmail(ctx, email, password)
//
// Pass an address the sender of the request cannot choose: the address its connection came from or
// the one a proxy the server trusts records. A header such as [X-Forwarded-For] can hold addresses
// the sender wrote. A sender who can choose the address gets a new limit with each address it makes
// up.
//
// The header states the address without its zone. The zero [netip.Addr] states no address, whatever
// address ctx carries.
//
// [rate limits]: https://supabase.com/docs/guides/auth/rate-limits
// [IP address forwarding]: https://supabase.com/docs/guides/auth/rate-limits/ip-forwarding
// [X-Forwarded-For]: https://developer.mozilla.org/en-US/docs/Web/HTTP/Reference/Headers/X-Forwarded-For#security_and_privacy_concerns
func WithForwardedFor(ctx context.Context, address netip.Addr) context.Context {
	// The address is stored without its zone, so no zone reaches the header. netip.ParseAddr
	// accepts any text as a zone, a line break included. net/http fails a request whose header
	// value holds a line break, so whoever chose that text could fail the call.
	return context.WithValue(ctx, forwardedForKey{}, address.WithZone(""))
}

// forwardedFor returns the address that [WithForwardedFor] put on ctx and whether a request states
// it, which is when ctx carries one and it is valid.
func forwardedFor(ctx context.Context) (netip.Addr, bool) {
	address, ok := ctx.Value(forwardedForKey{}).(netip.Addr)
	return address, ok && address.IsValid()
}
