package main

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type dailyInput struct {
	Date string `json:"date"`
}
type historyInput struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

func tool(c config, name, description string) *mcp.Tool {
	destructive, openWorld := false, true
	t := &mcp.Tool{Name: name, Description: description, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, DestructiveHint: &destructive, IdempotentHint: true, OpenWorldHint: &openWorld}}
	if c.authMode == "oauth" {
		t.Meta = mcp.Meta{"securitySchemes": []any{map[string]any{"type": "oauth2", "scopes": []string{nutritionScope}}}}
	}
	return t
}

func newHandler(c config, j *janusClient) http.Handler {
	s := mcp.NewServer(&mcp.Implementation{Name: "Praxis", Version: "1.0.0"}, &mcp.ServerOptions{Instructions: "Read recorded Nyx nutrition. Empty days mean no entries, not fasting. Values are estimates."})
	mcp.AddTool(s, tool(c, "get_today_nutrition", "Get today's recorded food, calories and protein in Europe/Dublin."),
		func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, map[string]any, error) {
			result, err := j.nutrition(ctx, "today", nil)
			return nil, result, err
		})
	mcp.AddTool(s, tool(c, "get_daily_nutrition", "Get recorded food, calories and protein for a Dublin calendar date (YYYY-MM-DD)."),
		func(ctx context.Context, _ *mcp.CallToolRequest, args dailyInput) (*mcp.CallToolResult, map[string]any, error) {
			if _, err := parseDay(args.Date); err != nil {
				return nil, nil, err
			}
			result, err := j.nutrition(ctx, "daily", url.Values{"date": {args.Date}})
			return nil, result, err
		})
	mcp.AddTool(s, tool(c, "get_nutrition_history", "Get daily calorie and protein totals, inclusive dates, at most 31 days."),
		func(ctx context.Context, _ *mcp.CallToolRequest, args historyInput) (*mcp.CallToolResult, map[string]any, error) {
			first, err := parseDay(args.Start)
			if err != nil {
				return nil, nil, err
			}
			last, err := parseDay(args.End)
			if err != nil {
				return nil, nil, err
			}
			// Use calendar arithmetic so year-spanning input cannot overflow a duration.
			if last.Before(first) || last.After(first.AddDate(0, 0, 30)) {
				return nil, nil, errors.New("History requires 1–31 inclusive days")
			}
			result, err := j.nutrition(ctx, "history", url.Values{"start": {args.Start}, "end": {args.End}})
			return nil, result, err
		})
	transport := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	endpoint := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/mcp" {
			http.NotFound(w, r)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		transport.ServeHTTP(w, r)
	})
	return newAuthGate(c, endpoint)
}
