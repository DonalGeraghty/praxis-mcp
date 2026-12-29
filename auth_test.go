package main

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func testKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func jwk(key *rsa.PrivateKey, id string) map[string]any {
	return map[string]any{"kty": "RSA", "kid": id, "alg": "RS256", "use": "sig", "n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()), "e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes())}
}

func sign(t *testing.T, key *rsa.PrivateKey, claims jwt.MapClaims, id string) string {
	t.Helper()
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	token.Header["kid"] = id
	raw, err := token.SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func validClaims(c config) jwt.MapClaims {
	return jwt.MapClaims{"iss": c.issuer, "aud": c.resource, "sub": c.subject, "azp": c.clientID, "scope": nutritionScope, "iat": time.Now().Unix(), "exp": time.Now().Add(5 * time.Minute).Unix()}
}

func TestOAuthOwnerAndDiscovery(t *testing.T) {
	c := testConfig()
	c.authMode = "oauth"
	key := testKey(t)
	requests := 0
	jwks := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Header.Get("Authorization") != "" {
			t.Error("Sent credential to JWKS endpoint")
		}
		writeJSON(w, 200, map[string]any{"keys": []any{jwk(key, "test")}})
	}))
	defer jwks.Close()
	gate := newAuthGate(c, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, map[string]any{"ok": true}) }))
	gate.keys.url, gate.keys.http = jwks.URL, jwks.Client()
	call := func(raw string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/mcp", nil)
		if raw != "" {
			r.Header.Set("Authorization", "Bearer "+raw)
		}
		w := httptest.NewRecorder()
		gate.ServeHTTP(w, r)
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("Missing no-store")
		}
		return w
	}
	for _, path := range []string{"/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp"} {
		w := httptest.NewRecorder()
		gate.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		var data map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil {
			t.Fatal(err)
		}
		if w.Code != 200 || data["resource"] != c.resource {
			t.Fatalf("Discovery: %v", data)
		}
	}
	if requests != 0 {
		t.Fatal("Discovery performed a startup network request")
	}
	if w := call(""); w.Code != 401 || !strings.Contains(w.Header().Get("WWW-Authenticate"), `resource_metadata="https://praxis.example/.well-known/oauth-protected-resource/mcp"`) {
		t.Fatalf("Missing challenge: %v", w.Header())
	}
	if w := call(sign(t, key, validClaims(c), "test")); w.Code != 200 {
		t.Fatalf("Valid token rejected: %s", w.Body.String())
	}
	for _, change := range []jwt.MapClaims{
		{"sub": "auth0|other"}, {"aud": "https://other.example"}, {"iss": "https://other.example/"},
		{"azp": "other-client"}, {"scope": "openid"}, {"scope": []string{nutritionScope}}, {"scope": "nutrition:read:all"},
		{"exp": 1}, {"iat": time.Now().Add(time.Hour).Unix()}, {"nbf": time.Now().Add(time.Hour).Unix()}, {"gty": "client-credentials"},
	} {
		claims := validClaims(c)
		for k, v := range change {
			claims[k] = v
		}
		if w := call(sign(t, key, claims, "test")); w.Code != 401 {
			t.Fatalf("Accepted invalid claims: %v", change)
		}
	}
	for _, missing := range []string{"exp", "iat", "iss", "aud", "sub", "azp", "scope"} {
		claims := validClaims(c)
		delete(claims, missing)
		if w := call(sign(t, key, claims, "test")); w.Code != 401 {
			t.Fatalf("Accepted missing %s", missing)
		}
	}
	for _, raw := range []string{sign(t, testKey(t), validClaims(c), "test"), "not-a-token", strings.Repeat("x", 16385), c.accessToken, sign(t, key, validClaims(c), "")} {
		if w := call(raw); w.Code != 401 {
			t.Fatal("Accepted invalid token")
		}
	}
	wrongAlgorithm := jwt.NewWithClaims(jwt.SigningMethodHS256, validClaims(c))
	wrongAlgorithm.Header["kid"] = "test"
	raw, err := wrongAlgorithm.SignedString([]byte("synthetic-key"))
	if err != nil {
		t.Fatal(err)
	}
	if call(raw).Code != 401 {
		t.Fatal("Accepted wrong signing algorithm")
	}
	if requests != 1 {
		t.Fatalf("Signing keys not cached: %d fetches", requests)
	}
	// OAuth metadata on the actual MCP tools is part of the client contract.
	r := httptest.NewRequest("POST", "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	r.Header.Set("Authorization", "Bearer "+sign(t, key, validClaims(c), "test"))
	// Build the OAuth tool set while retaining the test JWKS resolver.
	gate.next = newHandler(c, newJanusClient(c)).(*authGate).next
	w := httptest.NewRecorder()
	gate.ServeHTTP(w, r)
	if w.Code != 200 || strings.Count(w.Body.String(), `"securitySchemes"`) != 3 {
		t.Fatalf("OAuth tool metadata: %s", w.Body.String())
	}
}

func TestSigningKeyRotationAndFailure(t *testing.T) {
	key := testKey(t)
	id := "first"
	status := 200
	jwks := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []any{jwk(key, id)}})
	}))
	defer jwks.Close()
	c := testConfig()
	c.authMode = "oauth"
	g := newAuthGate(c, nil)
	g.keys.url, g.keys.http = jwks.URL, jwks.Client()
	if !g.verify(t.Context(), sign(t, key, validClaims(c), id)) {
		t.Fatal("Initial key rejected")
	}
	key, id = testKey(t), "second"
	g.keys.lastFetch = time.Now().Add(-6 * time.Second)
	if !g.verify(t.Context(), sign(t, key, validClaims(c), id)) {
		t.Fatal("Rotated key rejected")
	}
	status = 500
	g.keys.lastFetch, g.keys.expires = time.Now().Add(-6*time.Second), time.Now().Add(-time.Second)
	if g.verify(t.Context(), sign(t, key, validClaims(c), id)) {
		t.Fatal("Accepted expired key cache after fetch failure")
	}
}

func TestConfigurationFailsClosed(t *testing.T) {
	if err := testConfig().validate(); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*config){
		"http upstream":          func(c *config) { c.janusURL = "http://janus.example" },
		"upstream credentials":   func(c *config) { c.janusURL = "https://user:password@janus.example" },
		"upstream query":         func(c *config) { c.janusURL += "?query=value" },
		"missing upstream token": func(c *config) { c.janusToken = "" },
		"weak bearer":            func(c *config) { c.accessToken = "short" },
		"unknown mode":           func(c *config) { c.authMode = "invalid" },
		"port":                   func(c *config) { c.port = "0" },
		"missing owner":          func(c *config) { c.authMode = "oauth"; c.subject = "" },
		"missing client":         func(c *config) { c.authMode = "oauth"; c.clientID = "" },
		"issuer slash":           func(c *config) { c.authMode = "oauth"; c.issuer = "https://tenant.example" },
		"http issuer":            func(c *config) { c.authMode = "oauth"; c.issuer = "http://tenant.example/" },
		"resource path":          func(c *config) { c.authMode = "oauth"; c.resource = "https://praxis.example/" },
	} {
		t.Run(name, func(t *testing.T) {
			c := testConfig()
			mutate(&c)
			if err := c.validate(); err == nil {
				t.Fatalf("Accepted invalid %s", name)
			}
		})
	}
	c := testConfig()
	c.authMode, c.accessToken = "oauth", ""
	if err := c.validate(); err != nil {
		t.Fatal("OAuth required legacy bearer token")
	}
}
