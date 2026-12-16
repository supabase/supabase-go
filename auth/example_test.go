package auth_test

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/supabase/supabase-go/auth"
	"github.com/supabase/supabase-go/auth/customprovider"
	"github.com/supabase/supabase-go/auth/mfafactor"
	"github.com/supabase/supabase-go/auth/otp"
	"github.com/supabase/supabase-go/auth/signout"
	"github.com/supabase/supabase-go/auth/signup"
	"github.com/supabase/supabase-go/auth/userdelete"
	"github.com/supabase/supabase-go/auth/userinvite"
	"github.com/supabase/supabase-go/core/pagination"
)

// ExampleClient_GetClaims verifies an end-user token and branches on the ways verification can
// fail, so a caller sees how each maps to an HTTP response.
func ExampleClient_GetClaims() {
	client, err := auth.New("https://PROJECT_ID.supabase.co", "sb_publishable_...")
	if err != nil {
		fmt.Println(err)
		return
	}

	result, err := client.GetClaims(context.Background(), "END_USER_ACCESS_TOKEN")
	switch {
	case errors.Is(err, auth.ErrExpiredJWT):
		fmt.Println("token expired - ask the client to refresh")
	case errors.Is(err, auth.ErrNotYetValidJWT):
		fmt.Println("token not valid yet - reject")
	case errors.Is(err, auth.ErrMalformedJWT), errors.Is(err, auth.ErrInvalidSignature):
		fmt.Println("token forged or corrupt - reject")
	case err != nil:
		// Server-side verification failed, or the key set could not be fetched.
		if authError, ok := errors.AsType[*auth.Error](err); ok {
			fmt.Println("auth server rejected the token:", authError.HTTPStatus)
			return
		}
		fmt.Println(err)
	default:
		claims := result.Claims()
		fmt.Printf("verified user %s acting as %s\n", claims.Subject(), claims.Role())
	}
}

// ExampleClient_GetUser fetches the authenticated user's current profile from the Auth server.
// Prefer it over GetClaims only when a decision needs server-fresh data - here, whether the email
// is confirmed right now, not whether it was confirmed when the token was minted.
func ExampleClient_GetUser() {
	client, err := auth.New("https://PROJECT_ID.supabase.co", "sb_publishable_...")
	if err != nil {
		fmt.Println(err)
		return
	}

	result, err := client.GetUser(context.Background(), "END_USER_ACCESS_TOKEN")
	if err != nil {
		fmt.Println(err)
		return
	}
	user := result.User()
	if user.EmailConfirmedAt().IsZero() {
		fmt.Println("email not yet confirmed")
		return
	}
	fmt.Println("welcome back", user.Email())
}

// claimsContextKey types the request-context key the middleware stores verified claims under, so
// handlers retrieve them without string-typed lookups.
type claimsContextKey struct{}

// Example_middleware is the canonical backend pattern: HTTP middleware verifies the inbound bearer
// token once, rejects anything invalid and hands verified claims to the wrapped handler through the
// request context. The protected handler then authorizes from those claims and can attach the same
// verified token to a Database client so the query runs under the user's Row Level Security
// policies.
//
// Note: There is no formal "middleware" type in the standard library. This example follows the
// conventional decorator shape, whereby the wrapper is itself an [http.Handler] and so wrappers
// nest.
//
//	func middleware(next http.Handler) http.Handler
func Example_middleware() {
	client, err := auth.New("https://PROJECT_ID.supabase.co", "sb_publishable_...")
	if err != nil {
		fmt.Println(err)
		return
	}

	// authenticate is a middleware that deals only with authentication, the "who are you, and is
	// this token genuine?" question that is identical for every protected endpoint, thus exists as
	// reusable middleware. May also be referred to as the layer that performs universal identity
	// checks.
	authenticate := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			token, ok := bearerToken(request)
			if !ok {
				http.Error(writer, "missing bearer token", http.StatusUnauthorized)
				return
			}
			result, err := client.GetClaims(request.Context(), token)
			if err != nil {
				// Every verification failure is a 401 to ensure wire responses remain opaque,
				// intentionally stripping away the client's GetClaims returned error detail. This
				// prevents attackers from probing to explore which of their forgeries got the
				// furthest.
				http.Error(writer, "invalid token", http.StatusUnauthorized)
				return
			}
			request = request.WithContext(context.WithValue(request.Context(), claimsContextKey{}, result.Claims()))
			next.ServeHTTP(writer, request)
		})
	}

	// deleteAccount is a handler that has two jobs to do:
	// 1. Authorization check ("is this user allowed to do this particular thing?"), being a
	//    per-endpoint policy rather than a universal property of the token. In this case the check
	//    is to ensure that a second factor was used.
	// 2. The account deletion operation, now that we know the authorization check has succeeded.
	// May also be referred to as the layer that asserts per-route policy.
	deleteAccount := http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		// The middleware stores the claims, so a request without them reached this handler without
		// passing through it.
		claims, ok := request.Context().Value(claimsContextKey{}).(*auth.Claims)
		if !ok {
			http.Error(writer, "missing claims", http.StatusUnauthorized)
			return
		}

		// Step up: a destructive action demands a second factor.
		if claims.AuthenticatorAssuranceLevel() != "aal2" {
			http.Error(writer, "multi-factor authentication required", http.StatusForbidden)
			return
		}

		// claims.Subject() is the verified user ID. Attach the request's token to a Database client
		// through its access-token provider to delete only this user's rows under their Row Level
		// Security policies. The answer is a status alone, so nothing from the request is reflected
		// into a body.
		writer.WriteHeader(http.StatusAccepted)
	})

	http.Handle("/account/delete", authenticate(deleteAccount))
}

// bearerToken returns the token from an Authorization: Bearer header.
func bearerToken(request *http.Request) (string, bool) {
	header := request.Header.Get("Authorization")
	value, ok := strings.CutPrefix(header, "Bearer ")
	if !ok || value == "" {
		return "", false
	}
	return value, true
}

// ExampleClient_SignInWithPasswordByEmail signs a long-running service in once, as the account its
// operator created for it, and holds the Session rather than a token string: the session renews its
// access token on demand, and a Database client acts as this user with
// WithAccessTokenProvider(session.AccessToken). Signing out with the local scope when the service
// stops revokes this session alone, so other replicas signed in as the same account stay signed in.
func ExampleClient_SignInWithPasswordByEmail() {
	client, err := auth.New("https://PROJECT_ID.supabase.co", "sb_publishable_...")
	if err != nil {
		fmt.Println(err)
		return
	}
	ctx := context.Background()

	result, err := client.SignInWithPasswordByEmail(ctx, os.Getenv("SERVICE_EMAIL"), os.Getenv("SERVICE_PASSWORD"))
	if err != nil {
		fmt.Println(err)
		return
	}
	session := result.Session()
	defer func() {
		if _, err := session.SignOut(ctx, signout.WithLocalScope()); err != nil {
			fmt.Println(err)
		}
	}()

	fmt.Println("signed in as", session.User().Email())
}

// ExampleSession_AutoRefresh keeps a long-running service's session fresh for as long as the
// service runs. AutoRefresh blocks, so it runs on a goroutine of its own and is stopped by
// canceling its context, and the service waits for it to return before signing out, so that no
// refresh can land after the sign-out. Its return value says how the loop ended: nil for a
// cancellation or a sign-out, ErrSessionExpired for a session the server refused to renew.
func ExampleSession_AutoRefresh() {
	client, err := auth.New("https://PROJECT_ID.supabase.co", "sb_publishable_...")
	if err != nil {
		fmt.Println(err)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	result, err := client.SignInWithPasswordByEmail(ctx, os.Getenv("SERVICE_EMAIL"), os.Getenv("SERVICE_PASSWORD"))
	if err != nil {
		fmt.Println(err)
		return
	}
	session := result.Session()

	refreshing := make(chan error, 1)
	go func() { refreshing <- session.AutoRefresh(ctx) }()

	// The service's own work runs here, reading session.AccessToken as it goes, until it is time to
	// stop.

	cancel()
	if err := <-refreshing; err != nil {
		fmt.Println("session ended:", err)
	}
	if _, err := session.SignOut(context.Background(), signout.WithLocalScope()); err != nil {
		fmt.Println(err)
	}
}

// ExampleSession_AddEventListener reacts to the end of a session, telling a deliberate sign-out
// from an expiry by the reason the event carries. The listener runs on a goroutine the session
// starts for it, never on the one that changed the session, so it may call the session freely.
func ExampleSession_AddEventListener() {
	client, err := auth.New("https://PROJECT_ID.supabase.co", "sb_publishable_...")
	if err != nil {
		fmt.Println(err)
		return
	}
	ctx := context.Background()

	result, err := client.SignInWithPasswordByEmail(ctx, os.Getenv("SERVICE_EMAIL"), os.Getenv("SERVICE_PASSWORD"))
	if err != nil {
		fmt.Println(err)
		return
	}
	session := result.Session()

	remove := session.AddEventListener(func(event auth.SessionEvent) {
		switch event.Name() {
		case auth.SessionEventTokenRefreshed:
			fmt.Println("tokens rotated")
		case auth.SessionEventSignedOut:
			if event.SignOutReason() == auth.SignOutReasonSessionExpired {
				fmt.Println("the server refused to renew the session: sign in again")
				return
			}
			fmt.Println("signed out")
		}
	})
	defer remove()
}

// ExampleClient_SignUpByEmail registers users through an HTTP endpoint. With email confirmation on,
// a sign-up answers the user without a session, and the link in the confirmation email completes
// it, as the VerifyOTPByTokenHash example shows. An address that already has an account gets the
// same answer, so the endpoint reveals nothing about which addresses are registered.
func ExampleClient_SignUpByEmail() {
	client, err := auth.New("https://PROJECT_ID.supabase.co", "sb_publishable_...")
	if err != nil {
		fmt.Println(err)
		return
	}

	http.HandleFunc("POST /sign-up", func(writer http.ResponseWriter, request *http.Request) {
		result, err := client.SignUpByEmail(request.Context(),
			request.FormValue("email"), request.FormValue("password"),
			signup.WithUserMetadata(map[string]any{"display_name": request.FormValue("name")}))
		switch {
		case errors.Is(err, auth.ErrMissingEmailOrPhone):
			http.Error(writer, "enter an email address", http.StatusUnprocessableEntity)
			return
		case rejectedWith(err, "weak_password"):
			http.Error(writer, "choose a stronger password", http.StatusUnprocessableEntity)
			return
		case err != nil:
			http.Error(writer, "sign-up failed", http.StatusBadGateway)
			return
		}
		if result.Session() == nil {
			writer.WriteHeader(http.StatusAccepted)
			return
		}
		// The project confirms accounts at once, so the new user is signed in.
		keepSession(writer, result.Session())
		writer.WriteHeader(http.StatusCreated)
	})
}

// ExampleClient_VerifyOTPByTokenHash serves the route the project's emails link to, so that one
// route completes a sign-up, a magic link, an invitation, a recovery or an email change. Each email
// template points its link at the route with the token hash and the kind of code, the confirmation
// template as:
//
//	https://HOST/auth/confirm?token_hash={{ .TokenHash }}&type=email
//
// Where the route is served at the project's Site URL, {{ .SiteURL }} can stand in for
// https://HOST.
//
// A redemption that answers no session has confirmed the first address of a secure email change,
// which waits on the other.
func ExampleClient_VerifyOTPByTokenHash() {
	client, err := auth.New("https://PROJECT_ID.supabase.co", "sb_publishable_...")
	if err != nil {
		fmt.Println(err)
		return
	}

	http.HandleFunc("GET /auth/confirm", func(writer http.ResponseWriter, request *http.Request) {
		query := request.URL.Query()
		result, err := client.VerifyOTPByTokenHash(request.Context(), query.Get("token_hash"), otp.EmailType(query.Get("type")))
		switch {
		case rejectedWith(err, "otp_expired"):
			http.Error(writer, "this link has expired or was already used", http.StatusForbidden)
			return
		case err != nil:
			http.Error(writer, "confirmation failed", http.StatusBadGateway)
			return
		case result.Session() == nil:
			http.Redirect(writer, request, "/confirm-your-other-address", http.StatusSeeOther)
			return
		}
		keepSession(writer, result.Session())
		http.Redirect(writer, request, "/", http.StatusSeeOther)
	})
}

// ExampleClient_SignInWithOTPByEmail signs users in with a code emailed to them, over two requests
// from a page that keeps the address between them: the first sends the code and the second redeems
// it. The project's magic link email template carries the code, as {{ .Token }}, rather than a
// link. WithoutUserCreation keeps sign-in to the accounts that exist. The endpoint answers the
// server's refusal of an address with no account as it answers a send, so it reveals nothing about
// which addresses are registered.
func ExampleClient_SignInWithOTPByEmail() {
	client, err := auth.New("https://PROJECT_ID.supabase.co", "sb_publishable_...")
	if err != nil {
		fmt.Println(err)
		return
	}

	http.HandleFunc("POST /sign-in/code", func(writer http.ResponseWriter, request *http.Request) {
		_, err := client.SignInWithOTPByEmail(request.Context(), request.FormValue("email"), otp.WithoutUserCreation())
		switch {
		case rejectedWith(err, "over_email_send_rate_limit"):
			http.Error(writer, "wait before asking for another code", http.StatusTooManyRequests)
			return
		case err != nil && !rejectedWith(err, "otp_disabled"):
			http.Error(writer, "sending the code failed", http.StatusBadGateway)
			return
		}
		writer.WriteHeader(http.StatusAccepted)
	})

	http.HandleFunc("POST /sign-in/verify", func(writer http.ResponseWriter, request *http.Request) {
		result, err := client.VerifyOTPByEmail(request.Context(), request.FormValue("email"), request.FormValue("code"), otp.TypeEmail)
		switch {
		case rejectedWith(err, "otp_expired"):
			http.Error(writer, "the code is wrong or has expired", http.StatusUnauthorized)
			return
		case err != nil:
			http.Error(writer, "sign-in failed", http.StatusBadGateway)
			return
		}
		keepSession(writer, result.Session())
		writer.WriteHeader(http.StatusNoContent)
	})
}

// rejectedWith reports whether err is the Auth server's rejection with code.
func rejectedWith(err error, code string) bool {
	rejection, ok := errors.AsType[*auth.Error](err)
	return ok && rejection.Code == code
}

// sessionCookieName names the cookie that carries a browser's session ID.
const sessionCookieName = "session"

// browserSessions is the server-side session store these examples share. It keeps a browser signed
// in across requests while the user's tokens stay on the server. A handler that signs a user in
// stores their [*auth.Session] here under a new random session ID, and sends the browser that ID
// alone, in a cookie. The browser returns the cookie with each later request, and a handler finds
// the session again by the ID the cookie carries.
//
// The store is this process's memory. A restart empties it, other instances of the server cannot
// read it and nothing here expires or removes an entry. A production server keeps sessions in
// storage all its instances share, expires them and deletes a session's entry when its user signs
// out, as the [OWASP Session Management Cheat Sheet] describes.
//
// [OWASP Session Management Cheat Sheet]: https://cheatsheetseries.owasp.org/cheatsheets/Session_Management_Cheat_Sheet.html
var browserSessions sync.Map

// keepSession stores session in browserSessions under a new session ID, and sets a cookie that
// carries the ID to the browser the response goes to. The ID comes from [rand.Text], whose 128 or
// more random bits are too many to guess. MDN's [Set-Cookie] reference details the cookie's
// attributes:
//   - Path=/, so the browser sends it with requests to every path on the site
//   - Secure, so the browser sends it over HTTPS alone, localhost aside
//   - HttpOnly, so no script on the page can read it
//   - SameSite=Lax, so no other site can POST a form as the signed-in user: the browser leaves the
//     cookie off any request another site starts, unless it is a GET that changes the address bar's
//     URL, as following a link does
//
// [rand.Text]: https://pkg.go.dev/crypto/rand#Text
// [Set-Cookie]: https://developer.mozilla.org/en-US/docs/Web/HTTP/Reference/Headers/Set-Cookie
func keepSession(writer http.ResponseWriter, session *auth.Session) {
	id := rand.Text()
	browserSessions.Store(id, session)
	http.SetCookie(writer, &http.Cookie{Name: sessionCookieName, Value: id, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
}

// findSession returns the session browserSessions holds for the browser that sent request, by the
// session ID the request's cookie carries. It reports false when the request has no session cookie,
// as before the browser signs in, or when the store holds nothing under the cookie's ID, as after
// the server restarts.
func findSession(request *http.Request) (*auth.Session, bool) {
	cookie, err := request.Cookie(sessionCookieName)
	if err != nil {
		return nil, false
	}
	stored, ok := browserSessions.Load(cookie.Value)
	if !ok {
		return nil, false
	}
	session, ok := stored.(*auth.Session)
	return session, ok
}

// ExampleWithForwardedFor signs users in through an HTTP endpoint. The handler takes the address
// the request came from and puts it on the context of the sign-in. With IP address forwarding
// turned on, Supabase Auth counts the sign-in against that address, not this application server's.
//
// request.RemoteAddr holds the user's address when users connect to the server directly. Behind a
// proxy, it holds the proxy's address.
func ExampleWithForwardedFor() {
	client, err := auth.New("https://PROJECT_ID.supabase.co", "sb_secret_...")
	if err != nil {
		fmt.Println(err)
		return
	}

	http.HandleFunc("POST /sign-in", func(writer http.ResponseWriter, request *http.Request) {
		remote, err := netip.ParseAddrPort(request.RemoteAddr)
		if err != nil {
			http.Error(writer, "sign-in failed", http.StatusInternalServerError)
			return
		}
		ctx := auth.WithForwardedFor(request.Context(), remote.Addr())

		result, err := client.SignInWithPasswordByEmail(ctx, request.FormValue("email"), request.FormValue("password"))
		switch {
		case rejectedWith(err, "over_request_rate_limit"):
			http.Error(writer, "too many attempts, try again later", http.StatusTooManyRequests)
			return
		case err != nil:
			http.Error(writer, "sign-in failed", http.StatusUnauthorized)
			return
		}
		keepSession(writer, result.Session())
		writer.WriteHeader(http.StatusNoContent)
	})
}

// ExampleSession_UpdateUser changes a signed-in user's email address through an HTTP endpoint. The
// change waits on the user's confirmation, so the profile the server answers with still reads the
// old address, and NewEmail carries the new one until the link in the confirmation email reaches
// the route the VerifyOTPByTokenHash example serves. NewEmail is empty when no change waits on
// confirmation, as when the address submitted is the current one.
func ExampleSession_UpdateUser() {
	http.HandleFunc("POST /account/email", func(writer http.ResponseWriter, request *http.Request) {
		session, ok := findSession(request)
		if !ok {
			http.Error(writer, "sign in first", http.StatusUnauthorized)
			return
		}
		result, err := session.UpdateUser(request.Context(), auth.UserUpdate{Email: request.FormValue("email")})
		switch {
		case errors.Is(err, auth.ErrSignedOut), errors.Is(err, auth.ErrSessionExpired):
			http.Error(writer, "sign in again", http.StatusUnauthorized)
			return
		case err != nil:
			http.Error(writer, "changing the address failed", http.StatusBadGateway)
			return
		}
		if result.User().NewEmail() == "" {
			http.Redirect(writer, request, "/account", http.StatusSeeOther)
			return
		}
		http.Redirect(writer, request, "/account/confirm-your-new-address", http.StatusSeeOther)
	})
}

// fileStore keeps one session's state in a file only its owner can read, an absent file meaning
// nothing is stored.
type fileStore struct {
	path string
}

func (s fileStore) Load(_ context.Context) ([]byte, error) {
	state, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return state, err
}

func (s fileStore) Save(_ context.Context, state []byte) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(s.path, state, 0o600)
}

func (s fileStore) Delete(_ context.Context) error {
	if err := os.Remove(s.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// ExampleClient_SessionFromStore is a CLI whose session survives between invocations: each run
// restores the session the previous run persisted, or signs in when there is none or it has expired
// and persists the new one for the next. The program owns the file and its permissions, and
// persistence starts only once a sign-in has succeeded.
func ExampleClient_SessionFromStore() {
	client, err := auth.New("https://PROJECT_ID.supabase.co", "sb_publishable_...")
	if err != nil {
		fmt.Println(err)
		return
	}
	configurationDirectory, err := os.UserConfigDir()
	if err != nil {
		fmt.Println(err)
		return
	}
	store := fileStore{path: filepath.Join(configurationDirectory, "example-cli", "session.json")}
	ctx := context.Background()

	var session *auth.Session
	restored, err := client.SessionFromStore(ctx, store)
	switch {
	case err == nil:
		session = restored.Session()
	case errors.Is(err, auth.ErrNoStoredSession), errors.Is(err, auth.ErrSessionExpired):
		signedIn, signInErr := client.SignInWithPasswordByEmail(ctx, os.Getenv("EXAMPLE_EMAIL"), os.Getenv("EXAMPLE_PASSWORD"))
		if signInErr != nil {
			fmt.Println(signInErr)
			return
		}
		session = signedIn.Session()
		if persistErr := session.Persist(ctx, store); persistErr != nil {
			fmt.Println(persistErr)
			return
		}
	default:
		// The store could not be read, or the refresh failed transiently.
		fmt.Println(err)
		return
	}
	fmt.Println("signed in as", session.User().Email())
}

// ExampleClient_Admin provisions a user account from a back-office job. The secret key comes from
// the environment, never from source: it bypasses Row Level Security, so it belongs to server
// configuration alone. Admin creation sends no confirmation email - EmailConfirm marks the address
// trusted.
//
// The job could set Password too, and the user could then sign in at once. Security practice keeps
// anyone but the user from choosing their password, as the [OWASP Application Security Verification
// Standard] sets out, for reasons such as:
//   - a password the job sets is known to more than its user
//   - it stays the account's password until the user thinks to change it
//
// So the job sets none, and the user chooses their own through a recovery link, which GenerateLink
// mints.
//
// [OWASP Application Security Verification Standard]: https://github.com/OWASP/ASVS/blob/v5.0.0_release/5.0/en/0x15-V6-Authentication.md#v64-authentication-factor-lifecycle-and-recovery
func ExampleClient_Admin() {
	secretKey := os.Getenv("SUPABASE_SECRET_KEY")
	client, err := auth.New("https://PROJECT_ID.supabase.co", secretKey)
	if err != nil {
		fmt.Println(err)
		return
	}
	admin := client.Admin()

	result, err := admin.CreateUser(context.Background(), auth.UserAttributes{
		Email:        "ada@example.com",
		EmailConfirm: true,
		AppMetadata:  map[string]any{"team": "platform"},
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println("provisioned", result.User().Email())
}

// ExampleAdmin_CreateUser imports an account from a legacy authentication system. PasswordHash
// carries the stored bcrypt, scrypt or argon2 hash, so the user keeps their password across the
// migration - set it instead of Password, never alongside it.
func ExampleAdmin_CreateUser() {
	client, err := auth.New("https://PROJECT_ID.supabase.co", "sb_secret_...")
	if err != nil {
		fmt.Println(err)
		return
	}
	admin := client.Admin()

	// #nosec G101 -- the hash is a placeholder for the one the legacy store holds
	result, err := admin.CreateUser(context.Background(), auth.UserAttributes{
		Email:        "imported@example.com",
		EmailConfirm: true,
		PasswordHash: "$2y$10$HASH_FROM_THE_LEGACY_STORE",
		UserMetadata: map[string]any{"migrated_from": "legacy-auth"},
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println("migrated", result.User().Email())
}

// ExampleAdmin_UpdateUser suspends a user by banning sign-ins for three days, then lifts the ban
// early with the literal "none". Only the set fields change: everything else on the user stays as
// it is.
func ExampleAdmin_UpdateUser() {
	client, err := auth.New("https://PROJECT_ID.supabase.co", "sb_secret_...")
	if err != nil {
		fmt.Println(err)
		return
	}
	admin := client.Admin()
	ctx := context.Background()

	banned, err := admin.UpdateUser(ctx, "USER_ID", auth.UserAttributes{BanDuration: "72h"})
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println("banned until", banned.User().BannedUntil())

	restored, err := admin.UpdateUser(ctx, "USER_ID", auth.UserAttributes{BanDuration: "none"})
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println("ban lifted:", restored.User().BannedUntil().IsZero())
}

// ExampleAdmin_ListUsers walks every page of the project's users, the shape of a nightly
// reconciliation against a billing system. The walk leans on the server's page-size default and
// asks for each page by number. NextPage reports false on the last page, which ends the walk.
func ExampleAdmin_ListUsers() {
	client, err := auth.New("https://PROJECT_ID.supabase.co", "sb_secret_...")
	if err != nil {
		fmt.Println(err)
		return
	}
	admin := client.Admin()
	ctx := context.Background()

	for number := 1; ; {
		page, err := admin.ListUsers(ctx, pagination.WithPage(number))
		if err != nil {
			fmt.Println(err)
			return
		}
		for _, user := range page.Users() {
			fmt.Println(user.ID(), user.Email())
		}
		next, ok := page.NextPage()
		if !ok {
			break
		}
		number = next
	}
	fmt.Println("reconciled")
}

// ExampleAdmin_DeleteUser separates closing an account from erasing it. The soft delete ends every
// session and factor and obfuscates the contact details, but keeps the row readable for audit. The
// bare call makes no choice, so the server's default applies: the hard delete, for the moment the
// record itself must go, such as a data-protection erasure request.
func ExampleAdmin_DeleteUser() {
	client, err := auth.New("https://PROJECT_ID.supabase.co", "sb_secret_...")
	if err != nil {
		fmt.Println(err)
		return
	}
	admin := client.Admin()
	ctx := context.Background()

	if _, err := admin.DeleteUser(ctx, "USER_ID", userdelete.WithSoftDelete()); err != nil {
		fmt.Println(err)
		return
	}

	// Later, an erasure request arrives for the same account.
	if _, err := admin.DeleteUser(ctx, "USER_ID"); err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println("erased")
}

// ExampleAdmin_InviteUser brings a new user into a workspace. The server creates the account and
// sends the invitation email itself. The metadata lands on the created user for the accept page to
// read, and the redirect must be on the project's redirect allow list.
func ExampleAdmin_InviteUser() {
	client, err := auth.New("https://PROJECT_ID.supabase.co", "sb_secret_...")
	if err != nil {
		fmt.Println(err)
		return
	}
	admin := client.Admin()

	result, err := admin.InviteUser(context.Background(), "grace@example.com",
		userinvite.WithUserMetadata(map[string]any{"workspace": "platform", "invited_by": "ada@example.com"}),
		userinvite.WithRedirectTo("https://app.example.com/accept-invite"))
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println("invited", result.User().Email())
}

// ExampleAdmin_GenerateLink mints a password recovery link for the calling application to send
// through its own mailer - its own delivery provider, template and sender domain - rather than
// having the Auth server send its built-in recovery email. The server sends nothing here: that is
// the point of generating a link instead of triggering the email flow.
func ExampleAdmin_GenerateLink() {
	client, err := auth.New("https://PROJECT_ID.supabase.co", "sb_secret_...")
	if err != nil {
		fmt.Println(err)
		return
	}
	admin := client.Admin()

	result, err := admin.GenerateLink(context.Background(), auth.
		NewLinkRequest("grace@example.com").
		RedirectTo("https://app.example.com/reset").
		Recovery())
	if err != nil {
		fmt.Println(err)
		return
	}

	// Hand the URL to the mailer. It is a credential: log it nowhere.
	fmt.Println(result.ActionLink())
}

// ExampleAdmin_SignOut responds to a reported credential leak by revoking every session the user
// holds. The token names whose sessions to revoke, and the bare call is the server's default
// scope - all of them. signout.WithOthersScope would spare the session the token belongs to,
// signout.WithLocalScope would end that session alone.
func ExampleAdmin_SignOut() {
	client, err := auth.New("https://PROJECT_ID.supabase.co", "sb_secret_...")
	if err != nil {
		fmt.Println(err)
		return
	}
	admin := client.Admin()

	if _, err := admin.SignOut(context.Background(), "END_USER_ACCESS_TOKEN"); err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println("all sessions revoked")
}

// ExampleAdmin_UpdateMFAFactor relabels a factor after the user moved their authenticator app to a
// new device, so sign-in prompts and support conversations name the device they actually hold.
func ExampleAdmin_UpdateMFAFactor() {
	client, err := auth.New("https://PROJECT_ID.supabase.co", "sb_secret_...")
	if err != nil {
		fmt.Println(err)
		return
	}
	admin := client.Admin()

	result, err := admin.UpdateMFAFactor(context.Background(), "USER_ID", "FACTOR_ID",
		mfafactor.WithFriendlyName("Personal phone"))
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println("renamed to", result.Factor().FriendlyName())
}

// ExampleAdmin_DeleteMFAFactor restores access for a user who lost the phone their authenticator
// app lived on: list the factors, remove the TOTP one, and the next sign-in can enroll a
// replacement.
func ExampleAdmin_DeleteMFAFactor() {
	client, err := auth.New("https://PROJECT_ID.supabase.co", "sb_secret_...")
	if err != nil {
		fmt.Println(err)
		return
	}
	admin := client.Admin()
	ctx := context.Background()

	result, err := admin.ListMFAFactors(ctx, "USER_ID")
	if err != nil {
		fmt.Println(err)
		return
	}
	for _, factor := range result.Factors() {
		if factor.Type() != "totp" {
			continue
		}
		if _, err := admin.DeleteMFAFactor(ctx, "USER_ID", factor.ID()); err != nil {
			fmt.Println(err)
			return
		}
		fmt.Println("removed", factor.FriendlyName())
	}
}

// ExampleAdmin_CreateCustomProvider onboards an enterprise customer whose workforce signs in
// through the customer's own identity provider. OIDC needs only the issuer beyond the client
// credential the customer registered - the server discovers the endpoints from it, and rejects the
// registration if discovery fails, so a misconfiguration surfaces here rather than at a user's
// sign-in. The identifier carries the custom: prefix the server requires.
func ExampleAdmin_CreateCustomProvider() {
	client, err := auth.New("https://PROJECT_ID.supabase.co", "sb_secret_...")
	if err != nil {
		fmt.Println(err)
		return
	}
	admin := client.Admin()

	definition := customprovider.New(
		"custom:acme-corp",
		"Acme Corp SSO",
		"CLIENT_ID_FROM_THE_CUSTOMER",
		"CLIENT_SECRET_FROM_THE_CUSTOMER",
	).OIDC("https://login.acme.example").
		Scopes("openid", "profile", "email")

	result, err := admin.CreateCustomProvider(context.Background(), definition)
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println("registered", result.CustomProvider().Identifier())
}

// ExampleAdmin_UpdateCustomProvider disables a provider during an incident at the customer's
// identity provider, keeping its configuration intact for the moment it is trusted again. An option
// carried is an instruction, an option absent leaves the stored value alone.
func ExampleAdmin_UpdateCustomProvider() {
	client, err := auth.New("https://PROJECT_ID.supabase.co", "sb_secret_...")
	if err != nil {
		fmt.Println(err)
		return
	}
	admin := client.Admin()

	result, err := admin.UpdateCustomProvider(context.Background(), "custom:acme-corp", customprovider.WithEnabled(false))
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(result.CustomProvider().Name(), "disabled")
}
