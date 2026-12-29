# Praxis MCP

**A secure, read-only gateway between personal applications and external AI clients.**

Praxis Connect V2 is the current ChatGPT-facing integration for Praxis MCP (previously Praxis Connect). The server exposes recorded nutrition data from Janus without giving the AI client database access or the user's normal application session.

[Atlas documentation](https://github.com/DonalGeraghty/atlas-docs) · [Janus API](https://github.com/DonalGeraghty/janus-api) · [Nyx UI](https://github.com/DonalGeraghty/nyx-ui)

## How it works

```mermaid
flowchart LR
    C[ChatGPT / MCP client] -->|OAuth access token| P[Praxis MCP]
    C -. Authorization .-> A[Auth0]
    P -->|Scoped nutrition token| J[Janus API]
    J --> F[(Firestore)]
    N[Nyx Account] -. Generate or revoke nutrition token .-> J
```

Praxis is a Go MCP server using the official MCP Go SDK and stateless Streamable HTTP at `/mcp`. The container targets Google Cloud Run. It has no database and does not call an AI provider.

| Tool | Purpose |
| --- | --- |
| `get_today_nutrition` | Today's recorded entries and totals |
| `get_daily_nutrition(date)` | Entries and totals for a selected date |
| `get_nutrition_history(start, end)` | Inclusive daily totals, up to 31 days |

Dates use Europe/Dublin and YYYY-MM-DD. Calories and protein are recorded estimates; a day without records does not establish zero consumption. Nutrition is the only currently exposed domain.

## Authentication

Production uses Auth0 OAuth with the `nutrition:read` permission, a predefined client and a single authorized owner. The resource server validates signed access tokens, issuer, audience, lifetime, subject, authorized client and scope. Client-credentials grants and the legacy static bearer token are rejected in OAuth mode. Only discovery metadata is public; MCP calls require authorization.

Praxis uses a separate revocable Janus nutrition token from Nyx Account for its upstream requests. This token is kept in Secret Manager, never sent to the MCP client. The Auth0 client secret belongs in the OAuth client configuration, not the Praxis server. Do not remove the application authorization gate when enabling Cloud Run invocation for an external client.

## Development

Install Go 1.26.5 or later, then:

```bash
go test ./...
go vet ./...
go build .
```

See [`.env.example`](.env.example) for supported environment variables. Export the required values securely, then start `./praxis-mcp` (`.\praxis-mcp.exe` on Windows), or use `go run .`. The server does not automatically load a .env file. It listens on `PORT` (default 8080) and validates required configuration before opening the listener. Tests use synthetic data and local HTTPS servers; no cloud credentials are required. CI also runs the race detector.

| Configuration | Purpose |
| --- | --- |
| `JANUS_API_URL` | Upstream HTTPS API |
| `JANUS_NUTRITION_TOKEN` | Scoped upstream credential |
| `PRAXIS_AUTH_MODE` | OAuth for production; bearer for private testing only |
| `PRAXIS_OAUTH_ISSUER`, `PRAXIS_OAUTH_RESOURCE` | Exact issuer and MCP audience |
| `PRAXIS_OAUTH_SUBJECT`, `PRAXIS_OAUTH_CLIENT_ID` | Authorized owner and client |
| `PRAXIS_ACCESS_TOKEN` | Independent inbound secret for private bearer-mode testing |

Never switch a publicly invokable service to bearer mode without first revoking public invocation. Never commit actual credential values.

## Deployment

[GitHub Actions](.github/workflows/deploy.yml) tests and builds the image, authenticates to Google Cloud using Workload Identity Federation, pushes to Artifact Registry and updates the existing Cloud Run service image. Deployments run on main or manual dispatch from main. The workflow preserves runtime configuration, secrets and invocation policy. The multi-stage Dockerfile builds a static Go binary and runs it as a non-root user in a distroless image with CA certificates.

Required Actions variables: `GCP_WORKLOAD_IDENTITY_PROVIDER` and `GCP_SERVICE_ACCOUNT`. Cloud Run uses a dedicated Praxis runtime identity. Provision runtime secrets, IAM and OAuth settings separately.

For shared infrastructure, architecture and operational documentation, start with [Atlas Docs](https://github.com/DonalGeraghty/atlas-docs).

## Go migration

The Go implementation preserves the Python gateway's three tool names, argument names, read-only annotations, OAuth tool metadata, protected-resource discovery paths, upstream routes and credential boundaries. The same runtime environment variables are used. OAuth continues to accept only RS256 tokens for the configured issuer, resource, owner and client, with expiry, issued-at and `nutrition:read` checks; client-credentials tokens remain rejected. Signing keys are fetched on demand from the configured issuer, cached for five minutes and refreshed on an unknown key, with a five-second refresh cooldown.

The Janus client reuses HTTP connections, retains a 15-second timeout and does not follow redirects. Upstream error bodies are never returned to MCP clients. Responses must be JSON objects no larger than 8 MiB; MCP request bodies are limited to 1 MiB. Dates and the 31-day inclusive history limit are checked before contacting Janus. The process handles SIGTERM for Cloud Run shutdown.

Reference behavior: [Python implementation at 1704eb8](https://github.com/DonalGeraghty/praxis-mcp/tree/1704eb8f294a2d1f513b2b6cf8957fef649d3337). Reviewed 2026-12-29. A source rewrite does not establish a production deployment or a measured startup-time improvement; verify OAuth discovery, rejection cases and all three tools after a controlled release, and compare Cloud Run startup metrics under equivalent settings.
