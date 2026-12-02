package cloudflare

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestFetchSnapshotParsesWorkersPagesAndHTTP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer test-token" {
			t.Fatalf("unexpected auth header: %s", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"data": {
				"viewer": {
					"accounts": [{
						"workersInvocationsAdaptive": [
							{"sum": {"requests": 1200, "subrequests": 50, "errors": 2}, "dimensions": {"scriptName": "api-worker"}}
						],
						"pagesFunctionsInvocationsAdaptiveGroups": [
							{"sum": {"requests": 88000, "subrequests": 0, "errors": 5}, "dimensions": {"scriptName": "pages-prod"}}
						],
						"httpByHost": [
							{"count": 450, "dimensions": {"clientRequestHTTPHost": "app.example.com", "edgeResponseStatus": 200}}
						],
						"topClients": [
							{"count": 300, "dimensions": {"clientIP": "198.51.100.1", "clientCountryName": "KW", "clientRequestHTTPHost": "app.example.com", "clientRequestPath": "/login", "userAgent": "Mozilla/5.0", "edgeResponseStatus": 200}}
						]
					}]
				}
			},
			"errors": null
		}`))
	}))
	defer srv.Close()

	snap, err := FetchSnapshot(
		context.Background(),
		srv.Client(),
		srv.URL,
		"test-token",
		"acc-123",
		time.Date(2026, 12, 1, 12, 30, 0, 0, time.UTC),
	)
	if err != nil {
		t.Fatalf("FetchSnapshot failed: %v", err)
	}
	if snap.TotalDailyRequests() != 89200 {
		t.Fatalf("expected 89200 total requests, got %d", snap.TotalDailyRequests())
	}
	if len(snap.Scripts) != 2 || len(snap.HostTraffic) != 1 || len(snap.TopClients) != 1 {
		t.Fatalf("unexpected slice lengths: scripts=%d traffic=%d clients=%d", len(snap.Scripts), len(snap.HostTraffic), len(snap.TopClients))
	}
}

func TestFetchSnapshotSurfacesGraphQLErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"data": null, "errors": [{"message": "unauthorized"}]}`))
	}))
	defer srv.Close()

	_, err := FetchSnapshot(context.Background(), srv.Client(), srv.URL, "bad", "acc", time.Now())
	if err == nil {
		t.Fatal("expected error when GraphQL returns errors")
	}
}

func TestFetchPagesScriptNamesAndResolve(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/accounts/acc-123/pages/projects" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"success": true,
			"result": [
				{
					"name": "ktech-crm-2",
					"production_script_name": "pages-worker--7300000-production",
					"preview_script_name": "pages-worker--7300000-preview"
				}
			],
			"result_info": {"page": 1, "total_pages": 1}
		}`))
	}))
	defer srv.Close()

	names, err := FetchPagesScriptNames(context.Background(), srv.Client(), srv.URL, "test-token", "acc-123")
	if err != nil {
		t.Fatalf("FetchPagesScriptNames failed: %v", err)
	}
	scripts := []ScriptUsage{
		{Kind: "pages_function", ScriptName: "pages-worker--7300000-production"},
		{Kind: "pages_function", ScriptName: "pages-worker--7300000-preview"},
		{Kind: "worker", ScriptName: "api-worker"},
	}
	ResolveScriptNames(scripts, names)
	if scripts[0].ScriptName != "ktech-crm-2" {
		t.Fatalf("expected ktech-crm-2, got %s", scripts[0].ScriptName)
	}
	if scripts[1].ScriptName != "ktech-crm-2 (preview)" {
		t.Fatalf("expected ktech-crm-2 (preview), got %s", scripts[1].ScriptName)
	}
	if scripts[2].ScriptName != "api-worker" {
		t.Fatalf("expected api-worker, got %s", scripts[2].ScriptName)
	}
}
