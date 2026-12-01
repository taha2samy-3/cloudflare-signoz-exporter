package statuspage

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFetchSummaryNormalizesStatusAndComponents(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{
			"status": {"indicator": "minor"},
			"components": [
				{"name": "Group Header", "status": "operational", "group": true},
				{"name": "Workers", "status": "degraded_performance", "group": false},
				{"name": "DNS", "status": "operational", "group": false}
			],
			"incidents": [
				{"status": "investigating"},
				{"status": "resolved"}
			]
		}`))
	}))
	defer srv.Close()

	snap, err := FetchSummary(context.Background(), srv.Client(), "cloudflare", srv.URL)
	if err != nil {
		t.Fatalf("FetchSummary failed: %v", err)
	}
	if snap.Severity != 1 || snap.ActiveIncidents != 1 {
		t.Fatalf("unexpected severity/incidents: %+v", snap)
	}
	if len(snap.Components) != 2 {
		t.Fatalf("expected 2 non-group components, got %d", len(snap.Components))
	}
	if snap.Components[0].Name != "Workers" || snap.Components[0].Severity != 1 {
		t.Fatalf("unexpected component[0]: %+v", snap.Components[0])
	}
}
