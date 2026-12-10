# Praxis MCP

A small, single-owner, read-only MCP gateway to Nyx nutrition via Janus. No database or AI provider calls. HTTP transport at /mcp.

## Tools

- get_today_nutrition: today's recorded meals, calories and protein (Europe/Dublin).
- get_daily_nutrition(date): one local calendar day, YYYY-MM-DD.
- get_nutrition_history(start, end): inclusive daily totals, up to 31 days.

Requires the external-LLM nutrition endpoints from [Janus PR #49](https://github.com/DonalGeraghty/janus-api/pull/49) to be deployed and a token generated in Nyx Account. Empty days mean no records, not zero actual consumption.

## Security and client compatibility

Two independent credentials: JANUS_NUTRITION_TOKEN for outbound Janus access, and PRAXIS_ACCESS_TOKEN for incoming requests. Generate the latter with Python secrets.token_urlsafe(32). Use secret storage, never commit either or put them in URLs or chat. Every HTTP route requires Authorization: Bearer <PRAXIS_ACCESS_TOKEN>; no unauthenticated mode. Intended only for a trusted single-owner client. Rotate both credentials if compromised. Use TLS outside localhost. Do not expose this service to multiple users using the same upstream token.

This version supports MCP clients that can send a custom bearer header. It does NOT implement OAuth discovery or an OAuth authorization server; ChatGPT's plugin connection requires supported authentication and workspace eligibility. Do not select unauthenticated access or bypass the gate to make a connection work. For a ChatGPT integration, add OAuth with a real identity provider, validate audience and owner identity, and test discovery and consent before using real data. The OpenAI API remote MCP tool can supply an authorization token separately, subject to API billing.

## Local development

Python 3.12:

    python -m venv .venv
    pip install -r requirements.txt
    python -m unittest discover -s tests -v

Activate the environment first. Set the three configuration environment variables from .env.example using your shell or secret manager; the server does not automatically load .env. Run python server.py. For local testing, use http://localhost:8080/mcp with the bearer header in a compatible MCP client.

## Cloud Run deployment (manual, after review)

Create two Secret Manager secrets named praxis-access-token and janus-nutrition-token, using the console or secure stdin. Grant the dedicated Praxis runtime service account Secret Manager Secret Accessor on these two secrets only. Enable Cloud Run, Cloud Build and Artifact Registry as needed. From the repository root:

    gcloud run deploy praxis-mcp --source . --region europe-west1 --service-account YOUR_PRAXIS_RUNTIME_SERVICE_ACCOUNT --set-env-vars JANUS_API_URL=https://janus-api-schep5xsoq-ew.a.run.app --set-secrets PRAXIS_ACCESS_TOKEN=praxis-access-token:latest,JANUS_NUTRITION_TOKEN=janus-nutrition-token:latest --no-allow-unauthenticated

This keeps the service behind Cloud Run IAM by default. For an external bearer-capable client, a deliberate later decision is required to allow network-level public invocation while retaining the application's bearer gate. Do not remove the application gate. Verify unauthenticated requests are denied, use a test account first, and confirm the three tools return the expected data. No automatic production deployment is configured.

## Tests

Two focused tests: date validation/tool forwarding, and HTTP authorization plus tool discovery. GitHub Actions runs them on pull requests. No real credentials or personal records in tests.

## Optional OAuth mode (Auth0)

The default bearer mode remains unchanged for private testing. OAuth mode replaces it completely; static Praxis tokens are not accepted in OAuth mode. Use a dedicated Auth0 tenant, a custom API with RS256 and identifier equal to the exact HTTPS MCP URL (including /mcp), and the permission nutrition:read. Enable Resource Parameter Compatibility Profile (RFC 8707) in tenant advanced settings. Use a predefined OAuth client with authorization code and S256 PKCE, and allowlist the exact redirect URI shown by ChatGPT. Use the Auth0 access token profile that emits azp and scope claims. Disable public signup, create only the owner, and copy the immutable user_id (sub) from Auth0 Users. Use a short access token lifetime; grant only nutrition:read. Enable refresh token rotation if using refresh tokens.

Set PRAXIS_AUTH_MODE=oauth, PRAXIS_OAUTH_ISSUER (exact issuer including trailing slash), PRAXIS_OAUTH_RESOURCE (exact MCP URL), PRAXIS_OAUTH_SUBJECT (owner user_id), PRAXIS_OAUTH_CLIENT_ID (predefined client ID). No Auth0 client secret is needed by Praxis; configure it in the OAuth client only if applicable. Retain JANUS_NUTRITION_TOKEN. Never share credentials in logs or Git. The resource server checks signature, issuer, audience, expiry, issued-at, subject, authorized party and scope; rejects client credentials grants. It publishes only public OAuth discovery metadata without authentication.

Deploy and test while Cloud Run is private first. Confirm the OAuth discovery response, unauthorized requests (including old static token), wrong subject/scope/audience and valid owner tool calls. Only after these checks explicitly allow Cloud Run public invocation for OAuth clients, keeping the application OAuth gate enabled. Verify the same denial tests externally. Do not switch a publicly invokable service back to bearer mode; revoke public invocation before rollback. ChatGPT connection and Auth0 tenant configuration must be tested separately. The GitHub workflow updates the image only, preserving service configuration.
