package telemetry

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/taha2samy-3/cloudflare-signoz-exporter/internal/cloudflare"
	"github.com/taha2samy-3/cloudflare-signoz-exporter/internal/statuspage"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/metric"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	semconv "go.opentelemetry.io/otel/semconv/v1.30.0"
)

// NewOTLPMeterProvider constructs a MeterProvider exporting via OTLP/HTTP.
func NewOTLPMeterProvider(
	ctx context.Context,
	endpointURL string,
	serviceName string,
) (*sdkmetric.MeterProvider, error) {
	exporter, err := otlpmetrichttp.New(ctx, otlpmetrichttp.WithEndpointURL(endpointURL))
	if err != nil {
		return nil, fmt.Errorf("create OTLP HTTP metric exporter: %w", err)
	}
	reader := sdkmetric.NewPeriodicReader(exporter, sdkmetric.WithInterval(60*time.Second))
	return NewMeterProviderWithReader(serviceName, reader)
}

// NewMeterProviderWithReader constructs a MeterProvider with an explicit reader (useful for tests).
func NewMeterProviderWithReader(
	serviceName string,
	reader sdkmetric.Reader,
) (*sdkmetric.MeterProvider, error) {
	res, err := resource.New(
		context.Background(),
		resource.WithAttributes(semconv.ServiceName(serviceName)),
	)
	if err != nil {
		return nil, fmt.Errorf("build OTel resource: %w", err)
	}
	return sdkmetric.NewMeterProvider(
		sdkmetric.WithResource(res),
		sdkmetric.WithReader(reader),
	), nil
}

// RecordMetrics emits Cloudflare usage and external provider status gauges and flushes them.
func RecordMetrics(
	ctx context.Context,
	mp *sdkmetric.MeterProvider,
	dailyLimit int64,
	cf *cloudflare.Snapshot,
	statuses []statuspage.Snapshot,
) error {
	meter := mp.Meter("cloudflare-signoz-exporter")

	if cf != nil {
		if err := recordCloudflareMetrics(ctx, meter, dailyLimit, *cf); err != nil {
			return err
		}
	}
	if len(statuses) > 0 {
		if err := recordStatuspageMetrics(ctx, meter, statuses); err != nil {
			return err
		}
	}

	if err := mp.ForceFlush(ctx); err != nil {
		return fmt.Errorf("force flush metrics: %w", err)
	}
	return nil
}

func recordCloudflareMetrics(
	ctx context.Context,
	meter metric.Meter,
	dailyLimit int64,
	cf cloudflare.Snapshot,
) error {
	totalReqs := cf.TotalDailyRequests()
	remaining := max(int64(0), dailyLimit-totalReqs)
	usagePct := math.Round((float64(totalReqs)/float64(dailyLimit))*10000.0) / 100.0

	totalGauge, err := meter.Int64Gauge(
		"cloudflare.workers_pages.daily_requests_total",
		metric.WithDescription("Total Workers and Pages Functions requests in the current UTC day"),
		metric.WithUnit("{request}"),
	)
	if err != nil {
		return err
	}
	totalGauge.Record(ctx, totalReqs)

	limitGauge, err := meter.Int64Gauge(
		"cloudflare.workers_pages.daily_requests_limit",
		metric.WithDescription("Configured daily request limit for Workers and Pages Functions"),
		metric.WithUnit("{request}"),
	)
	if err != nil {
		return err
	}
	limitGauge.Record(ctx, dailyLimit)

	remainingGauge, err := meter.Int64Gauge(
		"cloudflare.workers_pages.daily_requests_remaining",
		metric.WithDescription("Remaining daily requests before hitting the configured limit"),
		metric.WithUnit("{request}"),
	)
	if err != nil {
		return err
	}
	remainingGauge.Record(ctx, remaining)

	pctGauge, err := meter.Float64Gauge(
		"cloudflare.workers_pages.daily_limit_usage_percent",
		metric.WithDescription("Percentage of daily Workers/Pages Functions request limit consumed"),
		metric.WithUnit("%"),
	)
	if err != nil {
		return err
	}
	pctGauge.Record(ctx, usagePct)

	scriptReqGauge, err := meter.Int64Gauge(
		"cloudflare.script.daily_requests",
		metric.WithDescription("Daily requests per Worker or Pages Function script"),
		metric.WithUnit("{request}"),
	)
	if err != nil {
		return err
	}
	scriptErrGauge, err := meter.Int64Gauge(
		"cloudflare.script.daily_errors",
		metric.WithDescription("Daily errors per Worker or Pages Function script"),
		metric.WithUnit("{error}"),
	)
	if err != nil {
		return err
	}
	for _, s := range cf.Scripts {
		attrs := metric.WithAttributes(
			attribute.String("script.name", s.ScriptName),
			attribute.String("script.kind", s.Kind),
		)
		scriptReqGauge.Record(ctx, s.Requests, attrs)
		scriptErrGauge.Record(ctx, s.Errors, attrs)
	}

	httpGauge, err := meter.Int64Gauge(
		"cloudflare.http.recent_requests",
		metric.WithDescription("Recent (15m) HTTP requests grouped by host and edge status code"),
		metric.WithUnit("{request}"),
	)
	if err != nil {
		return err
	}
	for _, h := range cf.HostTraffic {
		httpGauge.Record(ctx, h.Requests, metric.WithAttributes(
			attribute.String("http.host", h.Host),
			attribute.Int64("http.status_code", h.StatusCode),
		))
	}

	topClientGauge, err := meter.Int64Gauge(
		"cloudflare.http.top_client_requests",
		metric.WithDescription("Top 15m HTTP requests by client IP, country, host, path, user-agent, and status"),
		metric.WithUnit("{request}"),
	)
	if err != nil {
		return err
	}
	for _, c := range cf.TopClients {
		topClientGauge.Record(ctx, c.Requests, metric.WithAttributes(
			attribute.String("client.ip", c.ClientIP),
			attribute.String("client.country", c.Country),
			attribute.String("http.host", c.Host),
			attribute.String("http.path", c.Path),
			attribute.String("user_agent", c.UserAgent),
			attribute.Int64("http.status_code", c.StatusCode),
		))
	}

	return nil
}

func recordStatuspageMetrics(
	ctx context.Context,
	meter metric.Meter,
	statuses []statuspage.Snapshot,
) error {
	statusGauge, err := meter.Int64Gauge(
		"external_provider.status_severity",
		metric.WithDescription("Provider status severity (0=none, 1=minor, 2=major, 3=critical)"),
		metric.WithUnit("1"),
	)
	if err != nil {
		return err
	}
	incGauge, err := meter.Int64Gauge(
		"external_provider.active_incidents",
		metric.WithDescription("Number of unresolved incidents on the provider status page"),
		metric.WithUnit("{incident}"),
	)
	if err != nil {
		return err
	}
	compGauge, err := meter.Int64Gauge(
		"external_provider.component_severity",
		metric.WithDescription("Component status severity (0=operational, 1=degraded, 2=partial, 3=major, 4=maint)"),
		metric.WithUnit("1"),
	)
	if err != nil {
		return err
	}

	for _, snap := range statuses {
		statusGauge.Record(ctx, snap.Severity, metric.WithAttributes(
			attribute.String("provider", snap.Provider),
			attribute.String("indicator", snap.Indicator),
		))
		incGauge.Record(ctx, snap.ActiveIncidents, metric.WithAttributes(
			attribute.String("provider", snap.Provider),
		))
		for _, c := range snap.Components {
			compGauge.Record(ctx, c.Severity, metric.WithAttributes(
				attribute.String("provider", snap.Provider),
				attribute.String("component", c.Name),
				attribute.String("status", c.Status),
			))
		}
	}
	return nil
}
