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

Praxis is a Python 3.12 FastMCP server using HTTP at `/mcp`, deployed on Google Cloud Run. It has no database and does not call an AI provider.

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

Create and activate a Python 3.12 virtual environment, then:

```bash
pip install -r requirements.txt
python -m unittest discover -s tests -v
python server.py
```

See [`.env.example`](.env.example) for supported environment variables. Export the required values securely before starting; the server does not automatically load a .env file.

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

[GitHub Actions](.github/workflows/deploy.yml) tests and builds the image, authenticates to Google Cloud using Workload Identity Federation, pushes to Artifact Registry and updates the existing Cloud Run service image. Deployments run on main or manual dispatch from main. The workflow preserves runtime configuration, secrets and invocation policy.

Required Actions variables: `GCP_WORKLOAD_IDENTITY_PROVIDER` and `GCP_SERVICE_ACCOUNT`. Cloud Run uses a dedicated Praxis runtime identity. Provision runtime secrets, IAM and OAuth settings separately.

For shared infrastructure, architecture and operational documentation, start with [Atlas Docs](https://github.com/DonalGeraghty/atlas-docs).
