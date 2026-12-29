package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func testConfig() config {
	return config{port: "8080", authMode: "bearer", accessToken: strings.Repeat("x", 40), janusURL: "https://janus.example", janusToken: "synthetic-upstream-token",
		issuer: "https://tenant.example/", resource: "https://praxis.example/mcp", subject: "auth0|owner", clientID: "chat-client"}
}

func rpc(t *testing.T, handler http.Handler, method string, params any) map[string]any {
	t.Helper()
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(string(body)))
	req.Header.Set("Authorization", "Bearer "+testConfig().accessToken)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("HTTP %d: %s", w.Code, w.Body.String())
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("Missing no-store")
	}
	if w.Header().Get("Mcp-Session-Id") != "" {
		t.Fatal("Unexpected session state")
	}
	var response map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	return response
}

func TestMCPDiscoveryAndInitialization(t *testing.T) {
	c := testConfig()
	h := newHandler(c, newJanusClient(c))
	init := rpc(t, h, "initialize", map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "test", "version": "1"}})
	if init["error"] != nil || init["result"].(map[string]any)["serverInfo"].(map[string]any)["name"] != "Praxis" {
		t.Fatalf("Bad initialize: %v", init)
	}
	response := rpc(t, h, "tools/list", map[string]any{})
	tools := response["result"].(map[string]any)["tools"].([]any)
	if len(tools) != 3 {
		t.Fatalf("Tools: %v", tools)
	}
	want := map[string]int{"get_today_nutrition": 0, "get_daily_nutrition": 1, "get_nutrition_history": 2}
	for _, value := range tools {
		tool := value.(map[string]any)
		count, ok := want[tool["name"].(string)]
		if !ok {
			t.Fatalf("Unexpected tool: %v", tool)
		}
		annotations := tool["annotations"].(map[string]any)
		if annotations["readOnlyHint"] != true || annotations["destructiveHint"] != false || annotations["idempotentHint"] != true || annotations["openWorldHint"] != true {
			t.Fatalf("Annotations: %v", annotations)
		}
		schema := tool["inputSchema"].(map[string]any)
		if count > 0 && len(schema["required"].([]any)) != count {
			t.Fatalf("Required inputs: %v", schema)
		}
	}
}

func TestToolsForwardOnlyValidRequests(t *testing.T) {
	c := testConfig()
	var calls []string
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer "+c.janusToken {
			t.Error("Incorrect upstream method or credential")
		}
		calls = append(calls, r.URL.RequestURI())
		fmt.Fprint(w, `{"totals":{"calories":100},"data_status":"available"}`)
	}))
	defer upstream.Close()
	j := &janusClient{base: upstream.URL, token: c.janusToken, http: upstream.Client()}
	h := newHandler(c, j)
	for _, tc := range []struct {
		name string
		args map[string]any
		path string
	}{
		{"get_today_nutrition", map[string]any{}, "/today"},
		{"get_daily_nutrition", map[string]any{"date": "2026-12-10"}, "/daily?date=2026-12-10"},
		{"get_nutrition_history", map[string]any{"start": "2026-01-01", "end": "2026-01-31"}, "/history?end=2026-01-31&start=2026-01-01"},
		{"get_nutrition_history", map[string]any{"start": "2024-02-29", "end": "2024-02-29"}, "/history?end=2024-02-29&start=2024-02-29"},
	} {
		result := rpc(t, h, "tools/call", map[string]any{"name": tc.name, "arguments": tc.args})["result"].(map[string]any)
		if result["isError"] == true || result["structuredContent"].(map[string]any)["data_status"] != "available" {
			t.Fatalf("Result: %v", result)
		}
		if calls[len(calls)-1] != "/api/v1/external-llm/nutrition"+tc.path {
			t.Fatalf("URL: %v", calls)
		}
		text := result["content"].([]any)[0].(map[string]any)["text"].(string)
		if !strings.Contains(text, `"calories":100`) {
			t.Fatalf("Text output missing data: %s", text)
		}
	}
	before := len(calls)
	for _, args := range []map[string]any{
		{"start": "2026-01-01", "end": "2026-02-01"},
		{"start": "2026-01-02", "end": "2026-01-01"},
		{"start": "0001-01-01", "end": "9999-12-31"},
		{"start": "2026-02-29", "end": "2026-03-01"},
	} {
		result := rpc(t, h, "tools/call", map[string]any{"name": "get_nutrition_history", "arguments": args})["result"].(map[string]any)
		if result["isError"] != true {
			t.Fatalf("Accepted invalid range: %v", args)
		}
	}
	for _, args := range []map[string]any{{}, {"date": 12}, {"date": "2026-2-01"}, {"date": "0000-01-01"}} {
		response := rpc(t, h, "tools/call", map[string]any{"name": "get_daily_nutrition", "arguments": args})
		if response["error"] == nil && response["result"].(map[string]any)["isError"] != true {
			t.Fatalf("Accepted invalid date: %v", args)
		}
	}
	if len(calls) != before {
		t.Fatal("Invalid arguments reached Janus")
	}
}

func TestBearerGate(t *testing.T) {
	c := testConfig()
	h := newHandler(c, newJanusClient(c))
	for _, headers := range [][]string{nil, {"Bearer wrong"}, {"bearer " + c.accessToken}, {"Bearer " + c.accessToken, "Bearer " + c.accessToken}} {
		r := httptest.NewRequest("GET", "/mcp", nil)
		for _, header := range headers {
			r.Header.Add("Authorization", header)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 401 || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("WWW-Authenticate") != "Bearer" {
			t.Fatalf("Gate: %d %v", w.Code, w.Header())
		}
	}
}

func TestJanusFailuresDoNotLeakBodiesOrCredentials(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
	}{{401, "private upstream details"}, {500, "private upstream details"}, {200, "not-json"}, {200, "[]"}, {200, "null"}, {200, "{}{}"}} {
		t.Run(fmt.Sprint(tc.status, tc.body), func(t *testing.T) {
			upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(tc.status); fmt.Fprint(w, tc.body) }))
			defer upstream.Close()
			c := testConfig()
			j := &janusClient{base: upstream.URL, token: c.janusToken, http: upstream.Client()}
			response := rpc(t, newHandler(c, j), "tools/call", map[string]any{"name": "get_today_nutrition", "arguments": map[string]any{}})
			result := response["result"].(map[string]any)
			encoded, _ := json.Marshal(result)
			if result["isError"] != true || strings.Contains(string(encoded), "private upstream") || strings.Contains(string(encoded), c.janusToken) {
				t.Fatalf("Unsafe result: %v", result)
			}
		})
	}
}

func TestJanusDoesNotFollowRedirects(t *testing.T) {
	called := false
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true }))
	defer target.Close()
	source := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, http.StatusFound) }))
	defer source.Close()
	c := testConfig()
	j := newJanusClient(c)
	j.base, j.http.Transport = source.URL, source.Client().Transport
	if _, err := j.nutrition(context.Background(), "today", nil); err == nil || called {
		t.Fatal("Followed upstream redirect")
	}
}

func TestClientCancellation(t *testing.T) {
	c := testConfig()
	j := newJanusClient(c)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := j.nutrition(ctx, "today", nil); err == nil {
		t.Fatal("Ignored cancelled request")
	}
}

func TestUnknownRouteRequiresAuth(t *testing.T) {
	c := testConfig()
	h := newHandler(c, newJanusClient(c))
	for _, authenticated := range []bool{false, true} {
		r := httptest.NewRequest("GET", "/unknown", nil)
		if authenticated {
			r.Header.Set("Authorization", "Bearer "+c.accessToken)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		want := 401
		if authenticated {
			want = 404
		}
		if w.Code != want {
			t.Fatalf("Route returned %d", w.Code)
		}
	}
}

func TestUpstreamNumbersArePreserved(t *testing.T) {
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"synthetic_number":9007199254740993}`)
	}))
	defer upstream.Close()
	c := testConfig()
	j := &janusClient{base: upstream.URL, token: c.janusToken, http: upstream.Client()}
	response := rpc(t, newHandler(c, j), "tools/call", map[string]any{"name": "get_today_nutrition", "arguments": map[string]any{}})
	result := response["result"].(map[string]any)
	text := result["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(text, "9007199254740993") {
		t.Fatalf("Upstream number changed: %s", text)
	}
}

func TestHTTPBodyLimitAndStatelessMethods(t *testing.T) {
	c := testConfig()
	h := newHandler(c, newJanusClient(c))
	for _, method := range []string{"GET", "DELETE"} {
		r := httptest.NewRequest(method, "/mcp", nil)
		r.Header.Set("Authorization", "Bearer "+c.accessToken)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 405 || w.Header().Get("Allow") != "POST" || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("Stateless %s: %d %v", method, w.Code, w.Header())
		}
	}
	r := httptest.NewRequest("POST", "/mcp", strings.NewReader(strings.Repeat("x", (1<<20)+1)))
	r.Header.Set("Authorization", "Bearer "+c.accessToken)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 413 {
		t.Fatalf("Oversized request: %d", w.Code)
	}
}
