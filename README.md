# Praxis MCP

Praxis powers **Praxis Connect V2**, the ChatGPT integration for reading recorded nutrition data from Janus. It serves MCP over Streamable HTTP at `/mcp`.

| Tool | Returns |
| --- | --- |
| `get_today_nutrition` | Today's recorded entries and totals |
| `get_daily_nutrition(date)` | Entries and totals for a selected date |
| `get_nutrition_history(start, end)` | Daily totals for up to 31 days |

Dates use `YYYY-MM-DD` and the Europe/Dublin time zone. See [Atlas's MCP guide](https://github.com/DonalGeraghty/atlas-docs/blob/main/integrations/mcp.md) for connector setup, authentication and tool behavior.

## Develop locally

Use the Go version in [`go.mod`](go.mod). Run the checks with synthetic data:

```sh
go test ./...
go vet ./...
go build .
```

To start the service, export the settings in [`.env.example`](.env.example) into your shell, then run `go run .`. Praxis reads process environment variables and defaults to port 8080. For a private local test, use bearer mode with a dedicated token and an HTTPS Janus endpoint. Production uses Auth0 OAuth and a separate read-only Janus nutrition credential provided through Secret Manager.

## Release

The [release workflow](.github/workflows/deploy.yml) tests and builds the image, authenticates through Google Cloud Workload Identity Federation, pushes to Artifact Registry and updates the existing Cloud Run service image. Deployments run on `main`.

[Olympus](https://github.com/DonalGeraghty/olympus-infra) owns the Cloud Run runtime settings. [Atlas](https://github.com/DonalGeraghty/atlas-docs/blob/main/applications/praxis.md) records the architecture and migration history.
