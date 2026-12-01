# cloudflare-signoz-exporter

Lightweight Go CronJob exporter that collects:
- **Cloudflare Workers & Pages Functions** daily invocations vs. configurable daily limit (GraphQL Analytics API)
- **Cloudflare HTTP traffic** over the last 15 minutes by host and edge status code
- **Cloudflare & Hostinger** public Statuspage v2 health and component statuses

All metrics are exported over **OTLP/HTTP** to SigNoz OpenTelemetry Collector.

## Configuration

See [`.env.example`](.env.example). Credentials (`CLOUDFLARE_API_TOKEN`, `CLOUDFLARE_ACCOUNT_ID`) must be provided at runtime via environment variables or Vault Agent Injector.

## Local Development

```bash
go test -race ./...
go vet ./...
```
