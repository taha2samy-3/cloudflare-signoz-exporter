package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/taha2samy-3/cloudflare-signoz-exporter/internal/cloudflare"
	"github.com/taha2samy-3/cloudflare-signoz-exporter/internal/config"
	"github.com/taha2samy-3/cloudflare-signoz-exporter/internal/statuspage"
	"github.com/taha2samy-3/cloudflare-signoz-exporter/internal/telemetry"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	cfg, err := config.FromEnv()
	if err != nil {
		logger.Error("invalid configuration", "error", err)
		os.Exit(2)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	httpClient := &http.Client{Timeout: cfg.HTTPTimeout}
	var (
		cfSnap   *cloudflare.Snapshot
		statuses []statuspage.Snapshot
		hadErr   bool
	)

	snap, err := cloudflare.FetchSnapshot(
		ctx,
		httpClient,
		cloudflare.DefaultGraphQLURL,
		cfg.CloudflareAPIToken,
		cfg.CloudflareAccountID,
		time.Now(),
	)
	if err != nil {
		hadErr = true
		logger.Error("failed to fetch cloudflare analytics", "error", err)
	} else {
		for _, s := range snap.Scripts {
			if strings.HasPrefix(s.ScriptName, "pages-worker--") {
				if pageNames, err := cloudflare.FetchPagesScriptNames(
					ctx, httpClient, cloudflare.DefaultRESTURL, cfg.CloudflareAPIToken, cfg.CloudflareAccountID,
				); err != nil {
					logger.Warn("failed to resolve cloudflare pages project names", "error", err)
				} else {
					cloudflare.ResolveScriptNames(snap.Scripts, pageNames)
				}
				break
			}
		}
		cfSnap = &snap
		logger.Info(
			"fetched cloudflare usage",
			"daily_requests", snap.TotalDailyRequests(),
			"daily_limit", cfg.DailyRequestLimit,
			"scripts_count", len(snap.Scripts),
		)
	}

	if cfg.EnableStatuspage {
		for provider, url := range statuspage.ProviderURLs {
			st, err := statuspage.FetchSummary(ctx, httpClient, provider, url)
			if err != nil {
				hadErr = true
				logger.Error("failed to fetch statuspage", "provider", provider, "error", err)
				continue
			}
			statuses = append(statuses, st)
			logger.Info(
				"fetched provider status",
				"provider", st.Provider,
				"indicator", st.Indicator,
				"severity", st.Severity,
				"active_incidents", st.ActiveIncidents,
			)
		}
	}

	if cfSnap == nil && len(statuses) == 0 {
		logger.Error("no metrics collected from any source; skipping OTLP export")
		os.Exit(1)
	}

	mp, err := telemetry.NewOTLPMeterProvider(ctx, cfg.OTLPEndpointURL, cfg.ServiceName)
	if err != nil {
		logger.Error("failed to initialize OTLP meter provider", "error", err)
		os.Exit(1)
	}
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := mp.Shutdown(shutdownCtx); err != nil {
			logger.Error("failed to shutdown meter provider", "error", err)
		}
	}()

	if err := telemetry.RecordMetrics(ctx, mp, cfg.DailyRequestLimit, cfSnap, statuses); err != nil {
		logger.Error("failed to export metrics to OTLP", "error", err)
		os.Exit(1)
	}

	logger.Info("metrics exported successfully", "endpoint", cfg.OTLPEndpointURL)
	if hadErr {
		os.Exit(1)
	}
}
