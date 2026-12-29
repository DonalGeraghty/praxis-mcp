package main

import (
	"errors"
	"net/url"
	"os"
	"strconv"
	"strings"
)

const nutritionScope = "nutrition:read"

type config struct {
	port, authMode, accessToken         string
	janusURL, janusToken                string
	issuer, resource, subject, clientID string
}

func httpsURL(value string) (*url.URL, error) {
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.ContainsAny(value, "\r\n\"\\") {
		return nil, errors.New("URL must be HTTPS without credentials, query or fragment")
	}
	return u, nil
}

func loadConfig() (config, error) {
	c := config{
		port: os.Getenv("PORT"), authMode: os.Getenv("PRAXIS_AUTH_MODE"),
		accessToken: os.Getenv("PRAXIS_ACCESS_TOKEN"),
		janusURL:    strings.TrimRight(os.Getenv("JANUS_API_URL"), "/"), janusToken: os.Getenv("JANUS_NUTRITION_TOKEN"),
		issuer: os.Getenv("PRAXIS_OAUTH_ISSUER"), resource: os.Getenv("PRAXIS_OAUTH_RESOURCE"),
		subject: os.Getenv("PRAXIS_OAUTH_SUBJECT"), clientID: os.Getenv("PRAXIS_OAUTH_CLIENT_ID"),
	}
	if c.port == "" {
		c.port = "8080"
	}
	if c.authMode == "" {
		c.authMode = "bearer"
	}
	return c, c.validate()
}

func (c config) validate() error {
	p, err := strconv.Atoi(c.port)
	if err != nil || p < 1 || p > 65535 {
		return errors.New("PORT must be between 1 and 65535")
	}
	if _, err := httpsURL(c.janusURL); err != nil {
		return errors.New("JANUS_API_URL must be an HTTPS URL")
	}
	if c.janusToken == "" || strings.ContainsAny(c.janusToken, "\r\n") {
		return errors.New("Configure JANUS_NUTRITION_TOKEN")
	}
	switch c.authMode {
	case "bearer":
		if len(c.accessToken) < 32 || strings.ContainsAny(c.accessToken, "\r\n") {
			return errors.New("Configure PRAXIS_ACCESS_TOKEN with at least 32 bytes")
		}
	case "oauth":
		i, err := httpsURL(c.issuer)
		if err != nil || i.Path != "/" {
			return errors.New("Configure HTTPS OAuth issuer with trailing slash")
		}
		if _, err := httpsURL(c.resource); err != nil || !strings.HasSuffix(c.resource, "/mcp") || c.subject == "" || c.clientID == "" {
			return errors.New("Configure OAuth resource ending in /mcp, subject and client ID")
		}
	default:
		return errors.New("Invalid PRAXIS_AUTH_MODE")
	}
	return nil
}
