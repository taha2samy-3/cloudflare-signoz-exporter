package cloudflare

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	DefaultGraphQLURL = "https://api.cloudflare.com/client/v4/graphql"
	DefaultRESTURL    = "https://api.cloudflare.com/client/v4"
)

const accountUsageQuery = `
query AccountDailyUsage(
  $accountTag: String!,
  $dayStart: Time!,
  $dayEnd: Time!,
  $recentStart: Time!
) {
  viewer {
    accounts(filter: {accountTag: $accountTag}) {
      workersInvocationsAdaptive(
        limit: 50,
        filter: {datetime_geq: $dayStart, datetime_leq: $dayEnd},
        orderBy: [sum_requests_DESC]
      ) {
        sum { requests subrequests errors }
        dimensions { scriptName }
      }
      pagesFunctionsInvocationsAdaptiveGroups(
        limit: 50,
        filter: {datetime_geq: $dayStart, datetime_leq: $dayEnd},
        orderBy: [sum_requests_DESC]
      ) {
        sum { requests subrequests errors }
        dimensions { scriptName }
      }
      httpByHost: httpRequestsAdaptiveGroups(
        limit: 25,
        filter: {datetime_geq: $recentStart, datetime_leq: $dayEnd, requestSource: "eyeball"},
        orderBy: [count_DESC]
      ) {
        count
        dimensions { clientRequestHTTPHost edgeResponseStatus }
      }
      topClients: httpRequestsAdaptiveGroups(
        limit: 15,
        filter: {datetime_geq: $recentStart, datetime_leq: $dayEnd, requestSource: "eyeball"},
        orderBy: [count_DESC]
      ) {
        count
        dimensions {
          clientIP
          clientCountryName
          clientRequestHTTPHost
          clientRequestPath
          userAgent
          edgeResponseStatus
        }
      }
    }
  }
}`

// ScriptUsage holds daily invocation totals for a Worker or Pages Function.
type ScriptUsage struct {
	Kind        string
	ScriptName  string
	Requests    int64
	Subrequests int64
	Errors      int64
}

// HostStatusCount holds recent HTTP request volume by host and edge status.
type HostStatusCount struct {
	Host       string
	StatusCode int64
	Requests   int64
}

// ClientTraffic holds top recent HTTP traffic breakdown by IP, country, host, path, user-agent, and status.
type ClientTraffic struct {
	ClientIP   string
	Country    string
	Host       string
	Path       string
	UserAgent  string
	StatusCode int64
	Requests   int64
}

// Snapshot aggregates Cloudflare account usage for the current UTC day and last-15m HTTP traffic.
type Snapshot struct {
	Scripts     []ScriptUsage
	HostTraffic []HostStatusCount
	TopClients  []ClientTraffic
}

// TotalDailyRequests returns total Workers and Pages Functions requests in the snapshot.
func (s Snapshot) TotalDailyRequests() int64 {
	var total int64
	for _, item := range s.Scripts {
		total += item.Requests
	}
	return total
}

type graphQLResponse struct {
	Data struct {
		Viewer struct {
			Accounts []struct {
				Workers    []scriptRow    `json:"workersInvocationsAdaptive"`
				Pages      []scriptRow    `json:"pagesFunctionsInvocationsAdaptiveGroups"`
				HTTP       []httpRow      `json:"httpByHost"`
				TopClients []topClientRow `json:"topClients"`
			} `json:"accounts"`
		} `json:"viewer"`
	} `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

type scriptRow struct {
	Sum struct {
		Requests    int64 `json:"requests"`
		Subrequests int64 `json:"subrequests"`
		Errors      int64 `json:"errors"`
	} `json:"sum"`
	Dimensions struct {
		ScriptName string `json:"scriptName"`
	} `json:"dimensions"`
}

type httpRow struct {
	Count      int64 `json:"count"`
	Dimensions struct {
		Host   string `json:"clientRequestHTTPHost"`
		Status int64  `json:"edgeResponseStatus"`
	} `json:"dimensions"`
}

type topClientRow struct {
	Count      int64 `json:"count"`
	Dimensions struct {
		ClientIP  string `json:"clientIP"`
		Country   string `json:"clientCountryName"`
		Host      string `json:"clientRequestHTTPHost"`
		Path      string `json:"clientRequestPath"`
		UserAgent string `json:"userAgent"`
		Status    int64  `json:"edgeResponseStatus"`
	} `json:"dimensions"`
}

func mapScripts(rows []scriptRow, kind string) []ScriptUsage {
	out := make([]ScriptUsage, 0, len(rows))
	for _, r := range rows {
		name := r.Dimensions.ScriptName
		if name == "" {
			name = "unknown"
		}
		out = append(out, ScriptUsage{
			Kind:        kind,
			ScriptName:  name,
			Requests:    r.Sum.Requests,
			Subrequests: r.Sum.Subrequests,
			Errors:      r.Sum.Errors,
		})
	}
	return out
}

// FetchSnapshot queries Cloudflare GraphQL Analytics for current UTC day usage and recent HTTP traffic.
func FetchSnapshot(
	ctx context.Context,
	httpClient *http.Client,
	graphqlURL string,
	apiToken string,
	accountID string,
	now time.Time,
) (Snapshot, error) {
	if graphqlURL == "" {
		graphqlURL = DefaultGraphQLURL
	}
	current := now.UTC()
	dayStart := time.Date(current.Year(), current.Month(), current.Day(), 0, 0, 0, 0, time.UTC)
	recentStart := current.Add(-15 * time.Minute)
	if recentStart.Before(dayStart) {
		recentStart = dayStart
	}

	reqBody, err := json.Marshal(map[string]any{
		"query": accountUsageQuery,
		"variables": map[string]string{
			"accountTag":  accountID,
			"dayStart":    dayStart.Format(time.RFC3339),
			"dayEnd":      current.Format(time.RFC3339),
			"recentStart": recentStart.Format(time.RFC3339),
		},
	})
	if err != nil {
		return Snapshot{}, fmt.Errorf("marshal graphql request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, graphqlURL, bytes.NewReader(reqBody))
	if err != nil {
		return Snapshot{}, fmt.Errorf("build graphql request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+apiToken)
	req.Header.Set("Content-Type", "application/json")

	resp, err := httpClient.Do(req)
	if err != nil {
		return Snapshot{}, fmt.Errorf("execute graphql request: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return Snapshot{}, fmt.Errorf("read graphql response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Snapshot{}, fmt.Errorf("cloudflare graphql HTTP %d: %s", resp.StatusCode, string(bodyBytes))
	}

	var parsed graphQLResponse
	if err := json.Unmarshal(bodyBytes, &parsed); err != nil {
		return Snapshot{}, fmt.Errorf("decode graphql response: %w", err)
	}
	if len(parsed.Errors) > 0 {
		msgs := make([]string, 0, len(parsed.Errors))
		for _, e := range parsed.Errors {
			msgs = append(msgs, e.Message)
		}
		return Snapshot{}, fmt.Errorf("cloudflare graphql error: %s", strings.Join(msgs, "; "))
	}
	if len(parsed.Data.Viewer.Accounts) == 0 {
		return Snapshot{}, fmt.Errorf("cloudflare graphql returned no account data")
	}

	acc := parsed.Data.Viewer.Accounts[0]
	scripts := append(mapScripts(acc.Workers, "worker"), mapScripts(acc.Pages, "pages_function")...)
	traffic := make([]HostStatusCount, 0, len(acc.HTTP))
	for _, h := range acc.HTTP {
		host := h.Dimensions.Host
		if host == "" {
			host = "unknown"
		}
		traffic = append(traffic, HostStatusCount{
			Host:       host,
			StatusCode: h.Dimensions.Status,
			Requests:   h.Count,
		})
	}

	topClients := make([]ClientTraffic, 0, len(acc.TopClients))
	for _, c := range acc.TopClients {
		ua := c.Dimensions.UserAgent
		if len(ua) > 120 {
			ua = ua[:120]
		}
		topClients = append(topClients, ClientTraffic{
			ClientIP:   fallbackStr(c.Dimensions.ClientIP, "unknown"),
			Country:    fallbackStr(c.Dimensions.Country, "unknown"),
			Host:       fallbackStr(c.Dimensions.Host, "unknown"),
			Path:       fallbackStr(c.Dimensions.Path, "/"),
			UserAgent:  fallbackStr(ua, "(empty)"),
			StatusCode: c.Dimensions.Status,
			Requests:   c.Count,
		})
	}

	return Snapshot{Scripts: scripts, HostTraffic: traffic, TopClients: topClients}, nil
}

func fallbackStr(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

type pagesProjectsResponse struct {
	Success bool `json:"success"`
	Result  []struct {
		Name                 string `json:"name"`
		ProductionScriptName string `json:"production_script_name"`
		PreviewScriptName    string `json:"preview_script_name"`
	} `json:"result"`
	ResultInfo struct {
		Page       int `json:"page"`
		TotalPages int `json:"total_pages"`
	} `json:"result_info"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

// FetchPagesScriptNames maps Cloudflare internal Pages worker script names
// (e.g. "pages-worker--7300000-production") to human-readable Pages project names.
func FetchPagesScriptNames(
	ctx context.Context,
	httpClient *http.Client,
	restBaseURL string,
	apiToken string,
	accountID string,
) (map[string]string, error) {
	if restBaseURL == "" {
		restBaseURL = DefaultRESTURL
	}
	restBaseURL = strings.TrimRight(restBaseURL, "/")
	mapping := make(map[string]string)

	for page := 1; ; page++ {
		url := fmt.Sprintf("%s/accounts/%s/pages/projects?page=%d&per_page=10", restBaseURL, accountID, page)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, fmt.Errorf("build pages projects request: %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+apiToken)

		resp, err := httpClient.Do(req)
		if err != nil {
			return nil, fmt.Errorf("execute pages projects request: %w", err)
		}
		bodyBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if readErr != nil {
			return nil, fmt.Errorf("read pages projects response: %w", readErr)
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, fmt.Errorf("cloudflare pages API HTTP %d: %s", resp.StatusCode, string(bodyBytes))
		}

		var parsed pagesProjectsResponse
		if err := json.Unmarshal(bodyBytes, &parsed); err != nil {
			return nil, fmt.Errorf("decode pages projects response: %w", err)
		}
		if !parsed.Success && len(parsed.Errors) > 0 {
			return nil, fmt.Errorf("cloudflare pages API error: %s", parsed.Errors[0].Message)
		}

		for _, p := range parsed.Result {
			if p.Name == "" {
				continue
			}
			if p.ProductionScriptName != "" {
				mapping[p.ProductionScriptName] = p.Name
			}
			if p.PreviewScriptName != "" {
				mapping[p.PreviewScriptName] = p.Name + " (preview)"
			}
		}

		if parsed.ResultInfo.TotalPages <= page || len(parsed.Result) == 0 {
			break
		}
	}
	return mapping, nil
}

// ResolveScriptNames replaces internal Pages script IDs with project names when known.
func ResolveScriptNames(scripts []ScriptUsage, names map[string]string) {
	for i := range scripts {
		if resolved, ok := names[scripts[i].ScriptName]; ok && resolved != "" {
			scripts[i].ScriptName = resolved
		}
	}
}
