package statuspage

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// ProviderURLs maps external providers to their Atlassian Statuspage v2 summary endpoints.
var ProviderURLs = map[string]string{
	"cloudflare": "https://www.cloudflarestatus.com/api/v2/summary.json",
	"hostinger":  "https://statuspage.hostinger.com/api/v2/summary.json",
}

var indicatorSeverity = map[string]int64{
	"none":     0,
	"minor":    1,
	"major":    2,
	"critical": 3,
}

var componentSeverity = map[string]int64{
	"operational":          0,
	"degraded_performance": 1,
	"partial_outage":       2,
	"major_outage":         3,
	"under_maintenance":    4,
}

// ComponentStatus describes an individual service component from a status page.
type ComponentStatus struct {
	Name     string
	Status   string
	Severity int64
}

// Snapshot holds normalized provider health and component statuses.
type Snapshot struct {
	Provider        string
	Indicator       string
	Severity        int64
	ActiveIncidents int64
	Components      []ComponentStatus
}

type summaryResponse struct {
	Status struct {
		Indicator string `json:"indicator"`
	} `json:"status"`
	Components []struct {
		Name   string `json:"name"`
		Status string `json:"status"`
		Group  bool   `json:"group"`
	} `json:"components"`
	Incidents []struct {
		Status string `json:"status"`
	} `json:"incidents"`
}

// FetchSummary retrieves and normalizes a provider's Statuspage v2 summary JSON.
func FetchSummary(
	ctx context.Context,
	httpClient *http.Client,
	provider string,
	summaryURL string,
) (Snapshot, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, summaryURL, nil)
	if err != nil {
		return Snapshot{}, fmt.Errorf("build statuspage request: %w", err)
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return Snapshot{}, fmt.Errorf("fetch statuspage %s: %w", provider, err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return Snapshot{}, fmt.Errorf("read statuspage %s response: %w", provider, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Snapshot{}, fmt.Errorf("statuspage %s HTTP %d", provider, resp.StatusCode)
	}

	var parsed summaryResponse
	if err := json.Unmarshal(bodyBytes, &parsed); err != nil {
		return Snapshot{}, fmt.Errorf("decode statuspage %s JSON: %w", provider, err)
	}

	indicator := strings.ToLower(strings.TrimSpace(parsed.Status.Indicator))
	if indicator == "" {
		indicator = "none"
	}
	severity, ok := indicatorSeverity[indicator]
	if !ok {
		severity = 1
	}

	var activeIncidents int64
	for _, inc := range parsed.Incidents {
		if !strings.EqualFold(strings.TrimSpace(inc.Status), "resolved") {
			activeIncidents++
		}
	}

	components := make([]ComponentStatus, 0, len(parsed.Components))
	for _, c := range parsed.Components {
		if c.Group {
			continue
		}
		name := strings.TrimSpace(c.Name)
		if name == "" {
			name = "unknown"
		}
		st := strings.ToLower(strings.TrimSpace(c.Status))
		if st == "" {
			st = "operational"
		}
		compSev, exists := componentSeverity[st]
		if !exists {
			compSev = 1
		}
		components = append(components, ComponentStatus{
			Name:     name,
			Status:   st,
			Severity: compSev,
		})
	}

	return Snapshot{
		Provider:        provider,
		Indicator:       indicator,
		Severity:        severity,
		ActiveIncidents: activeIncidents,
		Components:      components,
	}, nil
}
