package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

type janusClient struct {
	base, token string
	http        *http.Client
}

func noRedirect(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }

func newJanusClient(c config) *janusClient {
	return &janusClient{base: c.janusURL, token: c.janusToken, http: &http.Client{Timeout: 15 * time.Second, CheckRedirect: noRedirect}}
}

func parseDay(value string) (time.Time, error) {
	day, err := time.Parse("2006-01-02", value)
	if err != nil || len(value) != 10 || day.Year() < 1 {
		return time.Time{}, errors.New("Use YYYY-MM-DD")
	}
	return day, nil
}

func (j *janusClient) nutrition(ctx context.Context, path string, params url.Values) (map[string]any, error) {
	address := j.base + "/api/v1/external-llm/nutrition/" + path
	if len(params) > 0 {
		address += "?" + params.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, errors.New("Janus nutrition unavailable")
	}
	req.Header.Set("Authorization", "Bearer "+j.token)
	resp, err := j.http.Do(req)
	if err != nil {
		return nil, errors.New("Janus nutrition unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Janus nutrition unavailable (HTTP %d)", resp.StatusCode)
	}
	// Bound upstream data and require exactly one JSON object. Never expose error bodies.
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20+1))
	if err != nil || len(body) > 8<<20 {
		return nil, errors.New("Janus nutrition unavailable")
	}
	var result map[string]any
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	if err := decoder.Decode(&result); err != nil || result == nil {
		return nil, errors.New("Janus nutrition unavailable")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, errors.New("Janus nutrition unavailable")
	}
	return result, nil
}
