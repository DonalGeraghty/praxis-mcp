package main

import (
	"context"
	"crypto/rsa"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

type oauthClaims struct {
	jwt.RegisteredClaims
	Client string `json:"azp"`
	Scope  string `json:"scope"`
	Grant  string `json:"gty"`
}

// Fetch only from the configured issuer, never URLs supplied by a token.
// Cache the issuer's signing keys for five minutes and refresh on key rotation.
type signingKeys struct {
	mu                 sync.Mutex
	url                string
	http               *http.Client
	keys               map[string]*rsa.PublicKey
	expires, lastFetch time.Time
}

func (k *signingKeys) key(ctx context.Context, id string) (*rsa.PublicKey, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	now := time.Now()
	if key := k.keys[id]; key != nil && now.Before(k.expires) {
		return key, nil
	}
	if now.Sub(k.lastFetch) < 5*time.Second {
		return nil, errors.New("Signing key unavailable")
	}
	k.lastFetch = now
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, k.url, nil)
	if err != nil {
		return nil, errors.New("Signing key unavailable")
	}
	resp, err := k.http.Do(req)
	if err != nil {
		return nil, errors.New("Signing key unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("Signing key unavailable")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20+1))
	if err != nil || len(body) > 1<<20 {
		return nil, errors.New("Signing key unavailable")
	}
	var document struct {
		Keys []struct {
			ID   string `json:"kid"`
			Type string `json:"kty"`
			Use  string `json:"use"`
			Alg  string `json:"alg"`
			N    string `json:"n"`
			E    string `json:"e"`
		} `json:"keys"`
	}
	if err := json.Unmarshal(body, &document); err != nil {
		return nil, errors.New("Signing key unavailable")
	}
	keys := make(map[string]*rsa.PublicKey)
	for _, entry := range document.Keys {
		if entry.ID == "" || entry.Type != "RSA" || (entry.Use != "" && entry.Use != "sig") || (entry.Alg != "" && entry.Alg != "RS256") {
			continue
		}
		n, nerr := base64.RawURLEncoding.DecodeString(entry.N)
		e, eerr := base64.RawURLEncoding.DecodeString(entry.E)
		if nerr != nil || eerr != nil || len(e) == 0 || len(e) > 4 {
			continue
		}
		exponent := new(big.Int).SetBytes(e).Int64()
		modulus := new(big.Int).SetBytes(n)
		if exponent < 3 || exponent > 2147483647 || exponent%2 == 0 || modulus.BitLen() < 2048 {
			continue
		}
		if _, duplicate := keys[entry.ID]; duplicate {
			return nil, errors.New("Signing key unavailable")
		}
		keys[entry.ID] = &rsa.PublicKey{N: modulus, E: int(exponent)}
	}
	k.keys, k.expires = keys, now.Add(5*time.Minute)
	if key := keys[id]; key != nil {
		return key, nil
	}
	return nil, errors.New("Signing key unavailable")
}

type authGate struct {
	config                    config
	next                      http.Handler
	keys                      *signingKeys
	metadataPath, metadataURL string
}

func newAuthGate(c config, next http.Handler) *authGate {
	g := &authGate{config: c, next: next}
	if c.authMode == "oauth" {
		u, _ := url.Parse(c.resource)
		g.metadataPath = "/.well-known/oauth-protected-resource" + u.Path
		g.metadataURL = u.Scheme + "://" + u.Host + g.metadataPath
		g.keys = &signingKeys{url: c.issuer + ".well-known/jwks.json", http: &http.Client{Timeout: 5 * time.Second, CheckRedirect: noRedirect}}
	}
	return g
}

func (g *authGate) verify(ctx context.Context, raw string) bool {
	if raw == "" || len(raw) > 16384 {
		return false
	}
	claims := &oauthClaims{}
	token, err := jwt.ParseWithClaims(raw, claims, func(t *jwt.Token) (any, error) {
		id, ok := t.Header["kid"].(string)
		if t.Method != jwt.SigningMethodRS256 || !ok || id == "" {
			return nil, errors.New("Invalid signing key")
		}
		return g.keys.key(ctx, id)
	}, jwt.WithValidMethods([]string{"RS256"}), jwt.WithIssuer(g.config.issuer), jwt.WithAudience(g.config.resource), jwt.WithSubject(g.config.subject), jwt.WithExpirationRequired(), jwt.WithIssuedAt())
	if err != nil || !token.Valid || claims.IssuedAt == nil || claims.Client != g.config.clientID || claims.Grant == "client-credentials" {
		return false
	}
	for _, scope := range strings.Fields(claims.Scope) {
		if scope == nutritionScope {
			return true
		}
	}
	return false
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

// The MCP transport sets its own cache header; enforce the gateway policy at
// response commit, just as the Python ASGI gate did.
type noStoreWriter struct{ http.ResponseWriter }

func (w noStoreWriter) WriteHeader(status int) {
	w.Header().Set("Cache-Control", "no-store")
	w.ResponseWriter.WriteHeader(status)
}

func (w noStoreWriter) Write(body []byte) (int, error) {
	w.Header().Set("Cache-Control", "no-store")
	return w.ResponseWriter.Write(body)
}

func (w noStoreWriter) Flush() {
	w.Header().Set("Cache-Control", "no-store")
	_ = http.NewResponseController(w.ResponseWriter).Flush()
}

func (w noStoreWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (g *authGate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w = noStoreWriter{w}
	w.Header().Set("Cache-Control", "no-store")
	if g.config.authMode == "oauth" && r.Method == http.MethodGet && (r.URL.Path == g.metadataPath || r.URL.Path == "/.well-known/oauth-protected-resource") {
		writeJSON(w, http.StatusOK, map[string]any{"resource": g.config.resource, "authorization_servers": []string{g.config.issuer}, "scopes_supported": []string{nutritionScope}, "bearer_methods_supported": []string{"header"}})
		return
	}
	values := r.Header.Values("Authorization")
	raw := ""
	if len(values) == 1 && strings.HasPrefix(values[0], "Bearer ") {
		raw = strings.TrimPrefix(values[0], "Bearer ")
	}
	valid := false
	challenge := "Bearer"
	if g.config.authMode == "oauth" {
		valid = g.verify(r.Context(), raw)
		challenge += ` resource_metadata="` + g.metadataURL + `", scope="` + nutritionScope + `"`
	} else {
		valid = len(g.config.accessToken) >= 32 && subtle.ConstantTimeCompare([]byte(raw), []byte(g.config.accessToken)) == 1
	}
	if !valid {
		w.Header().Set("WWW-Authenticate", challenge)
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
		return
	}
	g.next.ServeHTTP(w, r)
}
