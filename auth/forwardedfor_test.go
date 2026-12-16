package auth_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/supabase/supabase-go/auth"
	"github.com/supabase/supabase-go/auth/internal/testkit"
	"github.com/supabase/supabase-go/auth/otp"
	"github.com/supabase/supabase-go/auth/signout"
	"github.com/supabase/supabase-go/core/configuration"
)

// The IP addresses these tests state, each from a block reserved for documentation: the address of
// a request a server handles, the address of a later request and the address of one more.
var (
	requestAddress = netip.MustParseAddr("203.0.113.7")
	laterAddress   = netip.MustParseAddr("198.51.100.9")
	otherAddress   = netip.MustParseAddr("192.0.2.33")
)

// jwkSetPath is the path of the endpoint that publishes a project's signing keys.
const jwkSetPath = "/auth/v1/.well-known/jwks.json"

// statedRequest is one request the package sent: its path and the values of its Sb-Forwarded-For
// header.
type statedRequest struct {
	path         string
	forwardedFor []string
}

// sentTo is a request the package is expected to send to path, stating each of addresses in its
// Sb-Forwarded-For header.
func sentTo(path string, addresses ...netip.Addr) statedRequest {
	request := statedRequest{path: path}
	for _, address := range addresses {
		request.forwardedFor = append(request.forwardedFor, address.String())
	}
	return request
}

// equal reports whether r and other went to one path stating the same values in their
// Sb-Forwarded-For headers.
func (r statedRequest) equal(other statedRequest) bool {
	return r.path == other.path && slices.Equal(r.forwardedFor, other.forwardedFor)
}

// statedRecorder is an http.RoundTripper that records each request it is given, in order, before it
// sends the request on through next. It sits where an application's own transport sits, so it
// records a request as it leaves the SDK.
type statedRecorder struct {
	next http.RoundTripper

	mutex sync.Mutex
	sent  []statedRequest
}

func (r *statedRecorder) RoundTrip(request *http.Request) (*http.Response, error) {
	r.record(statedRequest{path: request.URL.Path, forwardedFor: slices.Clone(request.Header.Values("Sb-Forwarded-For"))})
	return r.next.RoundTrip(request)
}

// record adds request to the requests recorded.
func (r *statedRecorder) record(request statedRequest) {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	r.sent = append(r.sent, request)
}

// take removes the requests recorded since the last take and returns them in order.
func (r *statedRecorder) take() []statedRequest {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	taken := r.sent
	r.sent = nil
	return taken
}

// recordedClient builds a client wired to server and configured by options. It returns the client
// with the recorder of the requests the client sends.
func recordedClient(t *testing.T, server *sessionServer, options ...configuration.Option) (*auth.Client, *statedRecorder) {
	t.Helper()
	recorder := &statedRecorder{next: http.DefaultTransport}
	if server.server == nil {
		recorder.next = server
	}
	options = append([]configuration.Option{configuration.WithHTTPClient(&http.Client{Transport: recorder})}, options...)
	return server.client(t, options...), recorder
}

// assertStated asserts that the requests recorder has recorded since the last assertion are exactly
// want, in order.
func assertStated(t *testing.T, recorder *statedRecorder, want ...statedRequest) {
	t.Helper()
	if sent := recorder.take(); !slices.EqualFunc(sent, want, statedRequest.equal) {
		t.Errorf("requests sent = %q, want %q", sent, want)
	}
}

// sessionOf returns the session that result carries. When err is set it returns err and no session.
func sessionOf[Result interface{ Session() *auth.Session }](result Result, err error) (*auth.Session, error) {
	if err != nil {
		return nil, err
	}
	return result.Session(), nil
}

// TestWithForwardedFor proves what a request states in Sb-Forwarded-For for the addresses put on
// its call's context, with or without a header of that name configured on the Client. Each case
// also proves that a call made with a context that carries no address states what the Client states
// alone.
func TestWithForwardedFor(t *testing.T) {
	ipv4 := netip.MustParseAddr("203.0.113.7")
	ipv6 := netip.MustParseAddr("2001:db8::7")
	testCases := []struct {
		name       string
		configured string
		addresses  []netip.Addr
		want       []string
	}{
		{name: "no address"},
		{name: "IPv4 address", addresses: []netip.Addr{ipv4}, want: []string{"203.0.113.7"}},
		{name: "IPv6 address", addresses: []netip.Addr{ipv6}, want: []string{"2001:db8::7"}},
		{name: "IPv4-mapped IPv6 address", addresses: []netip.Addr{netip.MustParseAddr("::ffff:203.0.113.7")}, want: []string{"::ffff:203.0.113.7"}},
		{name: "later address on a context that carries one", addresses: []netip.Addr{ipv4, ipv6}, want: []string{"2001:db8::7"}},

		// A zone names a network interface of the host that parsed the address.
		{name: "address with a zone", addresses: []netip.Addr{netip.MustParseAddr("fe80::1%eth0")}, want: []string{"fe80::1"}},

		// netip.ParseAddr accepts any text as a zone. A line break sent in a header value would
		// fail the request.
		{name: "address whose zone holds a line break", addresses: []netip.Addr{netip.MustParseAddr("fe80::1%a\r\nInjected: b")}, want: []string{"fe80::1"}},

		// The zero address is not valid.
		{name: "zero address", addresses: []netip.Addr{{}}},
		{name: "zero address on a context that carries an address", addresses: []netip.Addr{ipv4, {}}},

		// WithHeader configures a header for every request the Client sends.
		{name: "configured header alone", configured: "198.51.100.1", want: []string{"198.51.100.1"}},
		{name: "address beside a configured header", configured: "198.51.100.1", addresses: []netip.Addr{ipv4}, want: []string{"203.0.113.7"}},
		{name: "zero address beside a configured header", configured: "198.51.100.1", addresses: []netip.Addr{{}}, want: []string{"198.51.100.1"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			var stated []string
			transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
				stated = slices.Clone(request.Header.Values("Sb-Forwarded-For"))
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("{}"))}, nil
			})
			options := []configuration.Option{configuration.WithHTTPClient(&http.Client{Transport: transport})}
			var wantAlone []string
			if testCase.configured != "" {
				options = append(options, configuration.WithHeader("Sb-Forwarded-For", testCase.configured))
				wantAlone = []string{testCase.configured}
			}
			client, err := auth.New("https://PROJECT_ID.supabase.co", "test-secret-key", options...)
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			ctx := t.Context()
			for _, address := range testCase.addresses {
				ctx = auth.WithForwardedFor(ctx, address)
			}

			if result, err := client.GetUser(ctx, "any-token"); result == nil || err != nil {
				t.Fatalf("GetUser = (%v, %v), want a result", result, err)
			}
			if !slices.Equal(stated, testCase.want) {
				t.Errorf("the call stated %q in Sb-Forwarded-For, want %q", stated, testCase.want)
			}
			if result, err := client.GetUser(t.Context(), "any-token"); result == nil || err != nil {
				t.Fatalf("GetUser with a context that carries no address = (%v, %v), want a result", result, err)
			}
			if !slices.Equal(stated, wantAlone) {
				t.Errorf("a call with a context that carries no address stated %q in Sb-Forwarded-For, want %q", stated, wantAlone)
			}
		})
	}
}

// TestEveryClientRequestStatesTheForwardedAddress proves that the request of each exported
// operation of a Client that sends one states the address its call's context carries. Its Admin
// does the same on each route an Admin operation takes to the server: a plain call, a call that
// reads response headers, a link request and a revocation.
func TestEveryClientRequestStatesTheForwardedAddress(t *testing.T) {
	const (
		adminUserID      = "a1b2c3d4-e5f6-4a7b-8c9d-0e1f2a3b4c5d"
		adminUsersPath   = "/auth/v1/admin/users"
		adminUserPath    = adminUsersPath + "/" + adminUserID
		generateLinkPath = "/auth/v1/admin/generate_link"
		email            = "ada@example.com"
		phone            = "15551234567"
		oneTimeCode      = "123456"
	)
	server := newSessionServer(t)
	for _, path := range []string{adminUsersPath, adminUserPath, generateLinkPath} {
		server.script(path, answer{status: http.StatusOK, body: "{}"})
	}
	// The stored session has expired, so restoring it refreshes it first.
	store := &recordingStore{}
	if err := server.signIn(t, server.client(t), expiredAlready).Persist(t.Context(), store); err != nil {
		t.Fatalf("Persist: %v", err)
	}
	claims := testkit.DefaultClaims()
	claims["sub"] = sessionUserID
	unexpiredToken := server.signer.Token(t, claims)
	claims["exp"] = time.Now().Add(-time.Minute).Unix()
	expiredToken := server.signer.Token(t, claims)
	// The server verifies a token signed with the legacy shared secret.
	legacyToken := testkit.CraftToken(t, "HS256", "", testkit.DefaultClaims())
	update := auth.UserUpdate{UserMetadata: map[string]any{"plan": "pro"}}

	client, recorder := recordedClient(t, server)
	testCases := []struct {
		name string
		path string
		call func(ctx context.Context) error
	}{
		{name: "SignUpByEmail", path: signupPath, call: func(ctx context.Context) error {
			_, err := client.SignUpByEmail(ctx, email, "pw")
			return err
		}},
		{name: "SignUpByPhone", path: signupPath, call: func(ctx context.Context) error {
			_, err := client.SignUpByPhone(ctx, phone, "pw")
			return err
		}},
		{name: "SignInWithOTPByEmail", path: otpPath, call: func(ctx context.Context) error {
			_, err := client.SignInWithOTPByEmail(ctx, email)
			return err
		}},
		{name: "SignInWithOTPByPhone", path: otpPath, call: func(ctx context.Context) error {
			_, err := client.SignInWithOTPByPhone(ctx, phone)
			return err
		}},
		{name: "VerifyOTPByEmail", path: verifyPath, call: func(ctx context.Context) error {
			_, err := client.VerifyOTPByEmail(ctx, email, oneTimeCode, otp.TypeEmail)
			return err
		}},
		{name: "VerifyOTPByPhone", path: verifyPath, call: func(ctx context.Context) error {
			_, err := client.VerifyOTPByPhone(ctx, phone, oneTimeCode, otp.TypeSMS)
			return err
		}},
		{name: "VerifyOTPByTokenHash", path: verifyPath, call: func(ctx context.Context) error {
			_, err := client.VerifyOTPByTokenHash(ctx, "token-hash", otp.TypeEmail)
			return err
		}},
		{name: "SignInWithPasswordByEmail", path: tokenPath, call: func(ctx context.Context) error {
			_, err := client.SignInWithPasswordByEmail(ctx, email, "pw")
			return err
		}},
		{name: "SignInWithPasswordByPhone", path: tokenPath, call: func(ctx context.Context) error {
			_, err := client.SignInWithPasswordByPhone(ctx, phone, "pw")
			return err
		}},
		{name: "GetUser", path: userPath, call: func(ctx context.Context) error {
			_, err := client.GetUser(ctx, unexpiredToken)
			return err
		}},
		{name: "GetClaims of a token the server verifies", path: userPath, call: func(ctx context.Context) error {
			_, err := client.GetClaims(ctx, legacyToken)
			return err
		}},
		{name: "UpdateUser", path: userPath, call: func(ctx context.Context) error {
			_, err := client.UpdateUser(ctx, unexpiredToken, update)
			return err
		}},
		{name: "SessionFromTokens with an unexpired access token", path: userPath, call: func(ctx context.Context) error {
			_, err := client.SessionFromTokens(ctx, unexpiredToken, "refresh-elsewhere")
			return err
		}},
		{name: "SessionFromTokens with an expired access token", path: tokenPath, call: func(ctx context.Context) error {
			_, err := client.SessionFromTokens(ctx, expiredToken, "refresh-elsewhere")
			return err
		}},
		{name: "SessionFromStore of an expired session", path: tokenPath, call: func(ctx context.Context) error {
			_, err := client.SessionFromStore(ctx, store)
			return err
		}},
		{name: "Admin.GetUser", path: adminUserPath, call: func(ctx context.Context) error {
			_, err := client.Admin().GetUser(ctx, adminUserID)
			return err
		}},
		{name: "Admin.ListUsers", path: adminUsersPath, call: func(ctx context.Context) error {
			_, err := client.Admin().ListUsers(ctx)
			return err
		}},
		{name: "Admin.GenerateLink", path: generateLinkPath, call: func(ctx context.Context) error {
			_, err := client.Admin().GenerateLink(ctx, auth.NewLinkRequest(email).MagicLink())
			return err
		}},
		{name: "Admin.SignOut", path: logoutPath, call: func(ctx context.Context) error {
			_, err := client.Admin().SignOut(ctx, unexpiredToken)
			return err
		}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if err := testCase.call(auth.WithForwardedFor(t.Context(), requestAddress)); err != nil {
				t.Fatalf("%s: %v", testCase.name, err)
			}
			assertStated(t, recorder, sentTo(testCase.path, requestAddress))
		})
	}
}

// TestSigningKeyDownloadStatesTheAddressOfTheCallThatStartsIt proves that the download of the
// project's signing keys states the address of the GetClaims call that starts it. Later calls
// verify with the downloaded keys and send nothing, whatever address their contexts carry.
func TestSigningKeyDownloadStatesTheAddressOfTheCallThatStartsIt(t *testing.T) {
	server := newSessionServer(t)
	client, recorder := recordedClient(t, server)
	accessToken, err := server.signIn(t, client, time.Hour).AccessToken(t.Context())
	if err != nil {
		t.Fatalf("AccessToken: %v", err)
	}
	assertStated(t, recorder, sentTo(tokenPath))

	calls := []struct {
		name    string
		address netip.Addr
		want    []statedRequest
	}{
		{name: "the call that starts the download", address: requestAddress, want: []statedRequest{sentTo(jwkSetPath, requestAddress)}},
		{name: "a later call stating another address", address: laterAddress},
		{name: "a later call stating no address"},
	}
	for _, call := range calls {
		result, err := client.GetClaims(auth.WithForwardedFor(t.Context(), call.address), accessToken)
		if err != nil {
			t.Fatalf("GetClaims in %s: %v", call.name, err)
		}
		if subject := result.Claims().Subject(); subject != sessionUserID {
			t.Errorf("GetClaims in %s verified subject %q, want %q", call.name, subject, sessionUserID)
		}
		assertStated(t, recorder, call.want...)
	}
}

// TestSessionStatesTheAddressOfEachCallsContext proves, for each way a Client makes a Session, that
// the Session states the address of each call's own context and keeps none. The request that makes
// the Session states the address of that call's context. A later refresh states the address of its
// own call's context. One made with a context that carries no address states none.
func TestSessionStatesTheAddressOfEachCallsContext(t *testing.T) {
	const (
		email       = "ada@example.com"
		phone       = "15551234567"
		oneTimeCode = "123456"
	)
	// path is where the request that makes the Session goes, "" when making it sends none.
	testCases := []struct {
		name string
		path string
		call func(ctx context.Context, t *testing.T, server *sessionServer, client *auth.Client) (*auth.Session, error)
	}{
		{name: "SignUpByEmail", path: signupPath, call: func(ctx context.Context, _ *testing.T, _ *sessionServer, client *auth.Client) (*auth.Session, error) {
			return sessionOf(client.SignUpByEmail(ctx, email, "pw"))
		}},
		{name: "SignUpByPhone", path: signupPath, call: func(ctx context.Context, _ *testing.T, _ *sessionServer, client *auth.Client) (*auth.Session, error) {
			return sessionOf(client.SignUpByPhone(ctx, phone, "pw"))
		}},
		{name: "VerifyOTPByEmail", path: verifyPath, call: func(ctx context.Context, _ *testing.T, _ *sessionServer, client *auth.Client) (*auth.Session, error) {
			return sessionOf(client.VerifyOTPByEmail(ctx, email, oneTimeCode, otp.TypeEmail))
		}},
		{name: "VerifyOTPByPhone", path: verifyPath, call: func(ctx context.Context, _ *testing.T, _ *sessionServer, client *auth.Client) (*auth.Session, error) {
			return sessionOf(client.VerifyOTPByPhone(ctx, phone, oneTimeCode, otp.TypeSMS))
		}},
		{name: "VerifyOTPByTokenHash", path: verifyPath, call: func(ctx context.Context, _ *testing.T, _ *sessionServer, client *auth.Client) (*auth.Session, error) {
			return sessionOf(client.VerifyOTPByTokenHash(ctx, "token-hash", otp.TypeEmail))
		}},
		{name: "SignInWithPasswordByEmail", path: tokenPath, call: func(ctx context.Context, _ *testing.T, _ *sessionServer, client *auth.Client) (*auth.Session, error) {
			return sessionOf(client.SignInWithPasswordByEmail(ctx, email, "pw"))
		}},
		{name: "SignInWithPasswordByPhone", path: tokenPath, call: func(ctx context.Context, _ *testing.T, _ *sessionServer, client *auth.Client) (*auth.Session, error) {
			return sessionOf(client.SignInWithPasswordByPhone(ctx, phone, "pw"))
		}},
		{name: "SessionFromTokens", path: userPath, call: func(ctx context.Context, t *testing.T, server *sessionServer, client *auth.Client) (*auth.Session, error) {
			claims := testkit.DefaultClaims()
			claims["sub"] = sessionUserID
			return sessionOf(client.SessionFromTokens(ctx, server.signer.Token(t, claims), "refresh-elsewhere"))
		}},
		{name: "SessionFromStore", call: func(ctx context.Context, t *testing.T, server *sessionServer, client *auth.Client) (*auth.Session, error) {
			// Another client stores an unexpired session, which restores with no request.
			store := &recordingStore{}
			if err := server.signIn(t, server.client(t), time.Hour).Persist(ctx, store); err != nil {
				return nil, err
			}
			return sessionOf(client.SessionFromStore(ctx, store))
		}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			server := newSessionServer(t)
			client, recorder := recordedClient(t, server)
			session, err := testCase.call(auth.WithForwardedFor(t.Context(), requestAddress), t, server, client)
			if err != nil || session == nil {
				t.Fatalf("%s = (%v, %v), want a session", testCase.name, session, err)
			}
			var wantMade []statedRequest
			if testCase.path != "" {
				wantMade = []statedRequest{sentTo(testCase.path, requestAddress)}
			}
			assertStated(t, recorder, wantMade...)

			if result, err := session.Refresh(auth.WithForwardedFor(t.Context(), laterAddress)); result == nil || err != nil {
				t.Fatalf("Refresh stating a later address = (%v, %v), want the empty result", result, err)
			}
			assertStated(t, recorder, sentTo(tokenPath, laterAddress))

			if result, err := session.Refresh(t.Context()); result == nil || err != nil {
				t.Fatalf("Refresh stating no address = (%v, %v), want the empty result", result, err)
			}
			assertStated(t, recorder, sentTo(tokenPath))
		})
	}
}

// TestEverySessionRequestStatesTheForwardedAddress proves that each request of each Session
// operation states the address its call's context carries, the refresh that an operation starts
// when the access token is inside the expiry margin included.
func TestEverySessionRequestStatesTheForwardedAddress(t *testing.T) {
	updateUser := func(ctx context.Context, session *auth.Session) error {
		_, err := session.UpdateUser(ctx, auth.UserUpdate{UserMetadata: map[string]any{"plan": "pro"}})
		return err
	}
	signOut := func(options ...signout.Option) func(ctx context.Context, session *auth.Session) error {
		return func(ctx context.Context, session *auth.Session) error {
			_, err := session.SignOut(ctx, options...)
			return err
		}
	}
	testCases := []struct {
		name     string
		lifetime time.Duration
		call     func(ctx context.Context, session *auth.Session) error
		want     []string
	}{
		{name: "AccessToken inside the expiry margin", lifetime: expiresSoon, want: []string{tokenPath}, call: func(ctx context.Context, session *auth.Session) error {
			_, err := session.AccessToken(ctx)
			return err
		}},
		{name: "Refresh", lifetime: time.Hour, want: []string{tokenPath}, call: func(ctx context.Context, session *auth.Session) error {
			_, err := session.Refresh(ctx)
			return err
		}},
		{name: "UpdateUser", lifetime: time.Hour, want: []string{userPath}, call: updateUser},
		{name: "UpdateUser inside the expiry margin", lifetime: expiresSoon, want: []string{tokenPath, userPath}, call: updateUser},
		{name: "SignOut", lifetime: time.Hour, want: []string{logoutPath}, call: signOut()},
		{name: "SignOut inside the expiry margin", lifetime: expiresSoon, want: []string{tokenPath, logoutPath}, call: signOut()},
		{name: "SignOut with the local scope", lifetime: time.Hour, want: []string{logoutPath}, call: signOut(signout.WithLocalScope())},
		{name: "SignOut with the local scope inside the expiry margin", lifetime: expiresSoon, want: []string{tokenPath, logoutPath}, call: signOut(signout.WithLocalScope())},
		{name: "SignOut with the others scope", lifetime: time.Hour, want: []string{logoutPath}, call: signOut(signout.WithOthersScope())},
		{name: "SignOut with the others scope inside the expiry margin", lifetime: expiresSoon, want: []string{tokenPath, logoutPath}, call: signOut(signout.WithOthersScope())},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			server := newSessionServer(t)
			client, recorder := recordedClient(t, server)
			session := server.signIn(t, client, testCase.lifetime)
			assertStated(t, recorder, sentTo(tokenPath))

			if err := testCase.call(auth.WithForwardedFor(t.Context(), requestAddress), session); err != nil {
				t.Fatalf("%s: %v", testCase.name, err)
			}
			want := make([]statedRequest, 0, len(testCase.want))
			for _, path := range testCase.want {
				want = append(want, sentTo(path, requestAddress))
			}
			assertStated(t, recorder, want...)
		})
	}
}

// TestSharedRefreshStatesTheAddressOfTheCallThatStartedIt proves that one refresh serves two calls
// that read a Session's access token at once, each with a context that carries an address of its
// own. The refresh states the address of the call that started it.
func TestSharedRefreshStatesTheAddressOfTheCallThatStartedIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		server := newInProcessSessionServer(t)
		client, recorder := recordedClient(t, server)
		session := server.signIn(t, client, expiresSoon)
		assertStated(t, recorder, sentTo(tokenPath))
		hold := make(chan struct{})
		server.script(tokenPath, answer{status: http.StatusOK, hold: hold})

		type outcome struct {
			accessToken string
			err         error
		}
		read := func(address netip.Addr) <-chan outcome {
			result := make(chan outcome, 1)
			go func() {
				accessToken, err := session.AccessToken(auth.WithForwardedFor(t.Context(), address))
				result <- outcome{accessToken, err}
			}()
			return result
		}

		// Each Wait returns once the read before it has blocked: the first on the server's held
		// answer and the second on the refresh the first started.
		started := read(requestAddress)
		synctest.Wait()
		waited := read(otherAddress)
		synctest.Wait()
		close(hold)
		first, second := <-started, <-waited
		minted := server.mintedTokens()
		if len(minted) != 2 {
			t.Fatalf("%d tokens minted, want the sign-in's and one refresh's", len(minted))
		}
		if want := (outcome{accessToken: minted[1]}); first != want || second != want {
			t.Errorf("the reads answered (%q, %v) and (%q, %v), want the refreshed token from both", first.accessToken, first.err, second.accessToken, second.err)
		}
		assertStated(t, recorder, sentTo(tokenPath, requestAddress))
	})
}

// TestAbandonedRefreshStatesTheAddressOfTheCallThatSendsIt proves that a call which joins a refresh
// and outlives its starter sends a refresh of its own, stating its own address. The starter's
// context ends while the refresh it started waits on the server, which abandons that refresh.
func TestAbandonedRefreshStatesTheAddressOfTheCallThatSendsIt(t *testing.T) {
	server := newSessionServer(t)
	client, recorder := recordedClient(t, server)
	session := server.signIn(t, client, expiredAlready)
	assertStated(t, recorder, sentTo(tokenPath))
	hold := make(chan struct{})
	defer close(hold)
	server.script(tokenPath, answer{status: http.StatusOK, hold: hold}, answer{status: http.StatusOK})

	starterContext, cancelStarter := context.WithCancel(auth.WithForwardedFor(t.Context(), requestAddress))
	defer cancelStarter()
	var starterErr error
	var group sync.WaitGroup
	group.Go(func() { _, starterErr = session.AccessToken(starterContext) })
	server.awaitRequests(t, tokenPath, 2)

	joinerContext := testkit.NewWaitObservingContext(auth.WithForwardedFor(t.Context(), otherAddress))
	var joinerToken string
	var joinerErr error
	group.Go(func() { joinerToken, joinerErr = session.AccessToken(joinerContext) })
	testkit.AwaitWaiting(t, joinerContext)
	cancelStarter()
	group.Wait()

	if !errors.Is(starterErr, context.Canceled) {
		t.Errorf("the starter's AccessToken returned %v, want context.Canceled", starterErr)
	}
	if minted := server.mintedTokens(); joinerErr != nil || len(minted) != 2 || joinerToken != minted[1] {
		t.Errorf("the joiner's AccessToken = (%q, %v) with %d tokens minted, want the token its own refresh obtained", joinerToken, joinerErr, len(minted))
	}
	assertStated(t, recorder, sentTo(tokenPath, requestAddress), sentTo(tokenPath, otherAddress))
}

// TestRefreshRetriesStateTheForwardedAddress proves that each attempt of a refresh that is retried
// states the address of the call that started it.
func TestRefreshRetriesStateTheForwardedAddress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		server := newInProcessSessionServer(t)
		client, recorder := recordedClient(t, server)
		session := server.signIn(t, client, expiredAlready)
		assertStated(t, recorder, sentTo(tokenPath))
		server.script(tokenPath, unavailable.answer(), answer{status: http.StatusOK})

		accessToken, err := session.AccessToken(auth.WithForwardedFor(t.Context(), requestAddress))
		if minted := server.mintedTokens(); err != nil || len(minted) != 2 || accessToken != minted[1] {
			t.Fatalf("AccessToken() = (%q, %v) with %d tokens minted, want the token the retry obtained", accessToken, err, len(minted))
		}
		assertStated(t, recorder, sentTo(tokenPath, requestAddress), sentTo(tokenPath, requestAddress))
	})
}

// TestAutoRefreshStatesTheAddressOfItsContext proves that the refresh AutoRefresh sends states the
// address of the context it runs with.
func TestAutoRefreshStatesTheAddressOfItsContext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		server := newInProcessSessionServer(t)
		client, recorder := recordedClient(t, server)
		session := server.signIn(t, client, time.Hour)
		assertStated(t, recorder, sentTo(tokenPath))
		ctx, cancel := context.WithCancel(auth.WithForwardedFor(t.Context(), requestAddress))
		defer cancel()
		returned := make(chan error, 1)
		go func() { returned <- session.AutoRefresh(ctx) }()

		time.Sleep(time.Hour - autoRefreshLead)
		synctest.Wait()
		assertStated(t, recorder, sentTo(tokenPath, requestAddress))
		assertHoldsMinted(t, server, session, 1)
		assertStopped(t, func() error {
			cancel()
			return <-returned
		})
	})
}

// TestContextsStateTheirOwnAddressesConcurrently proves that calls made through one Client on many
// goroutines at once, each with a context that carries an address of its own, each state their own.
func TestContextsStateTheirOwnAddressesConcurrently(t *testing.T) {
	const callers = 32
	var sent, mismatched atomic.Int32
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		// Each caller sends its address as its token too, so the two headers of a request must
		// agree.
		sent.Add(1)
		if request.Header.Get("Authorization") != "Bearer "+request.Header.Get("Sb-Forwarded-For") {
			mismatched.Add(1)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("{}"))}, nil
	})
	client, err := auth.New("https://PROJECT_ID.supabase.co", "test-secret-key", configuration.WithHTTPClient(&http.Client{Transport: transport}))
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	var group sync.WaitGroup
	for last := range byte(callers) {
		address := netip.AddrFrom4([4]byte{203, 0, 113, last})
		group.Go(func() {
			if result, err := client.GetUser(auth.WithForwardedFor(t.Context(), address), address.String()); result == nil || err != nil {
				t.Errorf("GetUser stating %s = (%v, %v), want a result", address, result, err)
			}
		})
	}
	group.Wait()
	if sent.Load() != callers || mismatched.Load() != 0 {
		t.Errorf("%d requests sent, %d of them stating another caller's address, want %d and 0", sent.Load(), mismatched.Load(), callers)
	}
}
