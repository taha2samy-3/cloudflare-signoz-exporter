package telemetry

import (
	"context"
	"testing"

	"github.com/taha2samy-3/cloudflare-signoz-exporter/internal/cloudflare"
	"github.com/taha2samy-3/cloudflare-signoz-exporter/internal/statuspage"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

func TestRecordMetricsExportsExpectedGauges(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	mp, err := NewMeterProviderWithReader("test-exporter", reader)
	if err != nil {
		t.Fatalf("NewMeterProviderWithReader: %v", err)
	}

	cf := &cloudflare.Snapshot{
		Scripts: []cloudflare.ScriptUsage{
			{Kind: "pages_function", ScriptName: "pages-prod", Requests: 90_000, Errors: 3},
		},
		HostTraffic: []cloudflare.HostStatusCount{
			{Host: "app.example.com", StatusCode: 200, Requests: 120},
		},
		TopClients: []cloudflare.ClientTraffic{
			{ClientIP: "198.51.100.1", Country: "KW", Host: "app.example.com", Path: "/login", UserAgent: "Mozilla/5.0", StatusCode: 200, Requests: 95},
		},
	}
	statuses := []statuspage.Snapshot{
		{
			Provider:        "hostinger",
			Indicator:       "none",
			Severity:        0,
			ActiveIncidents: 0,
			Components: []statuspage.ComponentStatus{
				{Name: "DNS", Status: "operational", Severity: 0},
			},
		},
	}

	if err := RecordMetrics(context.Background(), mp, 100_000, cf, statuses); err != nil {
		t.Fatalf("RecordMetrics: %v", err)
	}

	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatalf("reader.Collect: %v", err)
	}

	seen := map[string]bool{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			seen[m.Name] = true
		}
	}

	for _, required := range []string{
		"cloudflare.workers_pages.daily_requests_total",
		"cloudflare.workers_pages.daily_limit_usage_percent",
		"cloudflare.script.daily_requests",
		"cloudflare.http.recent_requests",
		"cloudflare.http.top_client_requests",
		"external_provider.status_severity",
		"external_provider.component_severity",
	} {
		if !seen[required] {
			t.Fatalf("expected metric %s to be recorded", required)
		}
	}
}
