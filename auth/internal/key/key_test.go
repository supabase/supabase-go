package key_test

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/supabase/supabase-go/auth/internal/key"
	"github.com/supabase/supabase-go/auth/internal/testkit"
)

// onlyKey parses a JWK Set document and returns its single key.
func onlyKey(t *testing.T, document []byte) key.Key {
	t.Helper()
	keys, err := key.ParseSet(document)
	if err != nil {
		t.Fatalf("ParseSet: %v", err)
	}
	if len(keys) != 1 {
		t.Fatalf("ParseSet returned %d keys, want 1", len(keys))
	}
	return keys[0]
}

// splitToken separates a compact JWT into the signing input a signature covers
// and the decoded signature bytes.
func splitToken(t *testing.T, jwt string) (signingInput string, signature []byte) {
	t.Helper()
	lastDot := strings.LastIndexByte(jwt, '.')
	signature, err := base64.RawURLEncoding.DecodeString(jwt[lastDot+1:])
	if err != nil {
		t.Fatalf("decoding signature: %v", err)
	}
	return jwt[:lastDot], signature
}

func TestSupported(t *testing.T) {
	for _, alg := range []string{"ES256", "ES384", "ES512", "RS256", "EdDSA", "Ed25519", "Ed448"} {
		if !key.Supported(alg) {
			t.Errorf("Supported(%q) = false, want true", alg)
		}
	}
	for _, alg := range []string{"HS256", "HS512", "none", ""} {
		if key.Supported(alg) {
			t.Errorf("Supported(%q) = true, want false", alg)
		}
	}
}

func TestVerifyRoundTrip(t *testing.T) {
	signers := map[string]testkit.Signer{
		"ES256": testkit.NewES256(t, "es"),
		"ES384": testkit.NewES384(t, "es"),
		"ES512": testkit.NewES512(t, "es"),
		"RS256": testkit.NewRS256(t, "rs"),
		"EdDSA": testkit.NewEdDSA(t, "ed"),
	}
	for name, signer := range signers {
		t.Run(name, func(t *testing.T) {
			signingKey := onlyKey(t, testkit.JWKSetDocument(t, signer))
			if signingKey.ID() != signer.KeyID() {
				t.Errorf("ID = %q, want %q", signingKey.ID(), signer.KeyID())
			}
			signingInput, signature := splitToken(t, signer.Token(t, testkit.DefaultClaims()))
			if err := signingKey.Verify(signer.Algorithm(), signingInput, signature); err != nil {
				t.Errorf("Verify: %v, want nil", err)
			}
		})
	}
}

func TestVerifyTamperedSigningInput(t *testing.T) {
	signer := testkit.NewES256(t, "es")
	signingKey := onlyKey(t, testkit.JWKSetDocument(t, signer))
	signingInput, signature := splitToken(t, signer.Token(t, testkit.DefaultClaims()))

	// Flip a byte of the signing input so the signature no longer matches.
	if err := signingKey.Verify(signer.Algorithm(), signingInput+"x", signature); err == nil {
		t.Error("Verify = nil, want an error for a tampered signing input")
	}
}

func TestVerifyTamperedSignature(t *testing.T) {
	signer := testkit.NewES256(t, "es")
	signingKey := onlyKey(t, testkit.JWKSetDocument(t, signer))
	signingInput, signature := splitToken(t, signer.TamperedToken(t, testkit.DefaultClaims()))

	if err := signingKey.Verify(signer.Algorithm(), signingInput, signature); err == nil {
		t.Error("Verify = nil, want an error for a tampered signature")
	}
}

func TestVerifyWrongKey(t *testing.T) {
	signer := testkit.NewES256(t, "es")
	other := testkit.NewES256(t, "es")
	signingKey := onlyKey(t, testkit.JWKSetDocument(t, other))
	signingInput, signature := splitToken(t, signer.Token(t, testkit.DefaultClaims()))

	if err := signingKey.Verify(signer.Algorithm(), signingInput, signature); err == nil {
		t.Error("Verify with a different key = nil, want an error")
	}
}

// jwkSetDocumentWith builds a JWK Set document of the signers' JWKs with
// overrides applied to each, a nil value removing the member.
func jwkSetDocumentWith(t *testing.T, overrides map[string]any, signers ...testkit.Signer) []byte {
	t.Helper()
	keys := make([]map[string]any, 0, len(signers))
	for _, signer := range signers {
		jwk := signer.PublicJWK()
		for name, value := range overrides {
			if value == nil {
				delete(jwk, name)
			} else {
				jwk[name] = value
			}
		}
		keys = append(keys, jwk)
	}
	document, err := json.Marshal(map[string]any{"keys": keys})
	if err != nil {
		t.Fatalf("marshaling JWK Set document: %v", err)
	}
	return document
}

func TestVerifyInfersAlgorithmFromKeyType(t *testing.T) {
	signers := map[string]testkit.Signer{
		"EC P-256 infers ES256":    testkit.NewES256(t, "es"),
		"EC P-384 infers ES384":    testkit.NewES384(t, "es"),
		"EC P-521 infers ES512":    testkit.NewES512(t, "es"),
		"RSA infers RS256":         testkit.NewRS256(t, "rs"),
		"OKP Ed25519 infers EdDSA": testkit.NewEdDSA(t, "ed"),
	}
	for name, signer := range signers {
		t.Run(name, func(t *testing.T) {
			signingKey := onlyKey(t, jwkSetDocumentWith(t, map[string]any{"alg": nil}, signer))
			signingInput, signature := splitToken(t, signer.Token(t, testkit.DefaultClaims()))
			if err := signingKey.Verify(signer.Algorithm(), signingInput, signature); err != nil {
				t.Errorf("Verify: %v, want nil via inferred algorithm", err)
			}
		})
	}
}

// outcome names what an error from Verify tells its caller.
func outcome(err error) string {
	switch {
	case err == nil:
		return "verifies"
	case errors.Is(err, key.ErrUnusable):
		return "unusable"
	default:
		return "does not verify"
	}
}

// TestVerifyBinding pins the algorithm a key binds from its kty, crv and alg,
// which the token header must name: a key binding none implemented here is
// unusable, and a header naming another algorithm does not verify.
func TestVerifyBinding(t *testing.T) {
	p256Signer := testkit.NewES256(t, "kid-1")
	p384Signer := testkit.NewES384(t, "kid-1")
	p521Signer := testkit.NewES512(t, "kid-1")
	rsaSigner := testkit.NewRS256(t, "kid-1")
	edSigner := testkit.NewEdDSA(t, "kid-1")
	ed448PublicKey := base64.RawURLEncoding.EncodeToString(make([]byte, 57))
	testCases := []struct {
		name         string
		signer       testkit.Signer
		jwkOverrides map[string]any
		want         string
	}{
		{"Ed25519 key whose alg is Ed25519", edSigner, map[string]any{"alg": "Ed25519"}, "verifies"},
		{"header naming Ed25519", edSigner.ProposingAlgorithm("Ed25519"), nil, "verifies"},
		{"header naming Ed448 for an Ed25519 key", edSigner.ProposingAlgorithm("Ed448"), nil, "does not verify"},
		{"header naming ES256 for an RSA key", rsaSigner.ProposingAlgorithm("ES256"), nil, "does not verify"},
		{"header naming ES256 for a P-384 key", p384Signer.ProposingAlgorithm("ES256"), nil, "does not verify"},
		{"RSA key whose alg is RS384", rsaSigner, map[string]any{"alg": "RS384"}, "unusable"},
		{"RSA key whose alg is ES256", rsaSigner, map[string]any{"alg": "ES256"}, "unusable"},
		{"P-256 key whose alg is ES384", p256Signer, map[string]any{"alg": "ES384"}, "unusable"},
		{"P-384 key whose alg is ES512", p384Signer, map[string]any{"alg": "ES512"}, "unusable"},
		{"P-521 key whose alg is ES256", p521Signer, map[string]any{"alg": "ES256"}, "unusable"},
		{"EC key on a curve that binds no algorithm", p256Signer, map[string]any{"crv": "P-224"}, "unusable"},
		{"symmetric key", p256Signer, map[string]any{"kty": "oct"}, "unusable"},
		{"Ed448 key", edSigner, map[string]any{"crv": "Ed448", "x": ed448PublicKey}, "unusable"},
		{"Ed25519 key whose alg is Ed448", edSigner, map[string]any{"alg": "Ed448"}, "unusable"},
		{"Ed448 key whose alg is Ed25519", edSigner, map[string]any{"crv": "Ed448", "alg": "Ed25519", "x": ed448PublicKey}, "unusable"},
		{"EC key whose material does not import", p256Signer, map[string]any{"x": "%"}, "unusable"},
		{"EC key whose point is not on its curve", p256Signer.ProposingAlgorithm("ES384"), map[string]any{"crv": "P-384", "alg": "ES384"}, "unusable"},
		{"RSA key whose material does not import", rsaSigner, map[string]any{"n": "%"}, "unusable"},
		{"Ed25519 key of the wrong size", edSigner, map[string]any{"x": base64.RawURLEncoding.EncodeToString(make([]byte, 31))}, "unusable"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			signingKey := onlyKey(t, jwkSetDocumentWith(t, testCase.jwkOverrides, testCase.signer))
			signingInput, signature := splitToken(t, testCase.signer.Token(t, testkit.DefaultClaims()))
			err := signingKey.Verify(testCase.signer.Algorithm(), signingInput, signature)
			if got := outcome(err); got != testCase.want {
				t.Errorf("Verify = %v (%s), want %s", err, got, testCase.want)
			}
		})
	}
}

// TestVerifyWrongLengthSignatureDoesNotVerify pins that an ECDSA signature
// verifies at the length of its curve alone: one of another length does not
// verify, and the key itself stays usable.
func TestVerifyWrongLengthSignatureDoesNotVerify(t *testing.T) {
	signers := map[string]testkit.Signer{
		"ES256": testkit.NewES256(t, "es"),
		"ES384": testkit.NewES384(t, "es"),
		"ES512": testkit.NewES512(t, "es"),
	}
	for name, signer := range signers {
		t.Run(name, func(t *testing.T) {
			signingKey := onlyKey(t, testkit.JWKSetDocument(t, signer))
			signingInput, signature := splitToken(t, signer.Token(t, testkit.DefaultClaims()))
			if err := signingKey.Verify(signer.Algorithm(), signingInput, signature[:len(signature)-1]); outcome(err) != "does not verify" {
				t.Errorf("Verify (one byte short) = %v, want a signature that does not verify", err)
			}

			// A zero byte ahead of s leaves r and s the integers they were, so
			// only its length tells this signature from the token's own.
			half := len(signature) / 2
			padded := slices.Concat(signature[:half], []byte{0}, signature[half:])
			if err := signingKey.Verify(signer.Algorithm(), signingInput, padded); outcome(err) != "does not verify" {
				t.Errorf("Verify (s padded with a zero byte) = %v, want a signature that does not verify", err)
			}
		})
	}
}

// TestVerifyES512ExampleFromRFC7515 verifies a signature this codebase did
// not make: the example JWS of RFC 7515, appendix A.4. Its payload is no claim
// set, so only Verify can take it.
func TestVerifyES512ExampleFromRFC7515(t *testing.T) {
	// cSpell:disable
	const (
		x   = "AekpBQ8ST8a8VcfVOTNl353vSrDCLLJXmPk06wTjxrrjcBpXp5EOnYG_NjFZ6OvLFV1jSfS9tsz4qUxcWceqwQGk"
		y   = "ADSmRA43Z1DSNx_RvcLI87cdL07l6jQyyBXMoxVg_l2Th-x3S1WDhjDly79ajL4Kkd0AZMaZmh9ubmf63e3kyMj2"
		jws = "eyJhbGciOiJFUzUxMiJ9.UGF5bG9hZA.AdwMgeerwtHoh-l192l60hp9wAHZFVJbLfD_UxMi70cwnZOYaRI1bKPWROc-mZZqwqT2SI-KGDKB34XO0aw_7XdtAG8GaSwFKdCAPZgoXD2YBJZCPEX3xKpRwcdOO8KpEHwJjyqOgzDO7iKvU8vcnwNrmxYbSW9ERBXukOXolLzeO_Jn"
	)
	// cSpell:enable

	jwkSet := func(yCoordinate string) []byte {
		return []byte(`{"keys":[{"kty":"EC","crv":"P-521","x":"` + x + `","y":"` + yCoordinate + `"}]}`)
	}
	signingInput, signature := splitToken(t, jws)

	if err := onlyKey(t, jwkSet(y)).Verify("ES512", signingInput, signature); err != nil {
		t.Errorf("Verify: %v, want nil for the example as published", err)
	}

	// The example's y begins with a zero byte. A publisher that strips it
	// names the same point, which the key pads back to the width of the curve.
	fullY, err := base64.RawURLEncoding.DecodeString(y)
	if err != nil {
		t.Fatalf("decoding the example's y: %v", err)
	}
	strippedY := base64.RawURLEncoding.EncodeToString(fullY[1:])
	if err := onlyKey(t, jwkSet(strippedY)).Verify("ES512", signingInput, signature); err != nil {
		t.Errorf("Verify: %v, want nil for a y without its leading zero byte", err)
	}
}

// TestVerifyES384TokenSignedByNode verifies a signature this codebase did not
// make: a token that Node.js signed with ES384 through the Web Crypto API.
func TestVerifyES384TokenSignedByNode(t *testing.T) {
	// The two constants are the two lines the script below printed on one
	// run, as `node fixture.mjs` under Node.js 24.18.0. Each run generates a
	// new key pair and discards the private key, so a new run replaces both
	// constants.
	//
	// The script signs with the Web Crypto API, the API supabase-js verifies
	// a token with. Before it prints, it checks the token as getClaims does
	// there: importKey on the JWK and then verify, both given the algorithm
	// object the token was signed with.
	//
	//	const { subtle } = crypto;
	//	const algorithm = {
	//	  name: "ECDSA",
	//	  namedCurve: "P-384",
	//	  hash: { name: "SHA-384" },
	//	};
	//	const encode = (data) => Buffer.from(data).toString("base64url");
	//
	//	const pair = await subtle.generateKey(algorithm, true, [
	//	  "sign",
	//	  "verify",
	//	]);
	//	const jwk = await subtle.exportKey("jwk", pair.publicKey);
	//	const header = encode(JSON.stringify({ alg: "ES384", typ: "JWT" }));
	//	const payload = encode(JSON.stringify({ sub: "fixture" }));
	//	const signingInput = `${header}.${payload}`;
	//	const data = new TextEncoder().encode(signingInput);
	//	const signature = await subtle.sign(algorithm, pair.privateKey, data);
	//
	//	const imported = await subtle.importKey("jwk", jwk, algorithm, true, [
	//	  "verify",
	//	]);
	//	if (!(await subtle.verify(algorithm, imported, signature, data))) {
	//	  throw new Error("the signature does not verify");
	//	}
	//
	//	console.log(JSON.stringify({ keys: [jwk] }));
	//	console.log(`${signingInput}.${encode(signature)}`);
	const (
		jwkSet = `{"keys":[{"key_ops":["verify"],"ext":true,"kty":"EC","x":"MlI7Zv0y8puFARMkHsNvKPSrVYa5u0e6V6WwhwAUatc7eNU96c18KPc33MFw8OgD","y":"HFPlmYF-qBbfusgBW2lDkLMh8vwKMEPhaK9yD0trD1Mlw2E81P3gUO6ZlouuI0dj","crv":"P-384"}]}`
		jws    = "eyJhbGciOiJFUzM4NCIsInR5cCI6IkpXVCJ9.eyJzdWIiOiJmaXh0dXJlIn0.uhYNLpEhhZQa6t5r2cy0bh-DB3WVBdlBSozcfd-vvaCCXRrT65eGIsK1VkuYRkEvJ_OXHu7vvRFpzZ6y2IZY2zywPhza0VoTn7qfd6B4nTLGmWIPx3ShQ-zuwcAywND0"
	)
	signingInput, signature := splitToken(t, jws)
	if err := onlyKey(t, []byte(jwkSet)).Verify("ES384", signingInput, signature); err != nil {
		t.Errorf("Verify: %v, want nil for the token as Node.js signed it", err)
	}
}

func TestParseSetMalformed(t *testing.T) {
	if _, err := key.ParseSet([]byte("not json")); err == nil {
		t.Error("ParseSet error = nil, want the decode error")
	}
}

// TestParseSetKeysArray pins how ParseSet reads a JSON document by its keys
// array, and by the lack of one.
func TestParseSetKeysArray(t *testing.T) {
	testCases := []struct {
		document string
		wantErr  bool
	}{
		{`{"keys":[]}`, false},
		{`{}`, true},
		{`{"keys":null}`, true},
		{`null`, true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.document, func(t *testing.T) {
			keys, err := key.ParseSet([]byte(testCase.document))
			if (err != nil) != testCase.wantErr {
				t.Errorf("ParseSet error = %v, want an error: %v", err, testCase.wantErr)
			}
			if len(keys) != 0 {
				t.Errorf("ParseSet returned %d keys, want none", len(keys))
			}
		})
	}
}
