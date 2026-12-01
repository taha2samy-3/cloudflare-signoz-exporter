package config

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultDailyRequestLimit = int64(100_000)
	DefaultHTTPTimeout       = 15 * time.Second
	DefaultOTLPEndpointURL   = "http://signoz-otel-collector.platform.svc.cluster.local:4318/v1/metrics"
	DefaultServiceName       = "cloudflare-signoz-exporter"
	DefaultSecretsFile       = "/vault/secrets/config.json"
)

// Config holds runtime settings loaded strictly from environment variables.
type Config struct {
	CloudflareAPIToken  string
	CloudflareAccountID string
	DailyRequestLimit   int64
	OTLPEndpointURL     string
	ServiceName         string
	EnableStatuspage    bool
	HTTPTimeout         time.Duration
}

func loadSecretsFile(path string) (map[string]string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read secrets file %s: %w", path, err)
	}
	var parsed map[string]string
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("parse secrets file %s: %w", path, err)
	}
	return parsed, nil
}

func getSetting(secrets map[string]string, key string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	if secrets != nil {
		return strings.TrimSpace(secrets[key])
	}
	return ""
}

// FromEnv loads and validates Config from the process environment (with optional Vault JSON file fallback).
func FromEnv() (Config, error) {
	secretsPath := strings.TrimSpace(os.Getenv("VAULT_SECRETS_FILE"))
	if secretsPath == "" {
		secretsPath = DefaultSecretsFile
	}
	secrets, err := loadSecretsFile(secretsPath)
	if err != nil {
		return Config{}, err
	}

	token := getSetting(secrets, "CLOUDFLARE_API_TOKEN")
	if token == "" {
		return Config{}, fmt.Errorf("missing required environment variable: CLOUDFLARE_API_TOKEN")
	}

	accountID := getSetting(secrets, "CLOUDFLARE_ACCOUNT_ID")
	if accountID == "" {
		return Config{}, fmt.Errorf("missing required environment variable: CLOUDFLARE_ACCOUNT_ID")
	}

	dailyLimit := DefaultDailyRequestLimit
	if raw := strings.TrimSpace(os.Getenv("CLOUDFLARE_DAILY_REQUEST_LIMIT")); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed <= 0 {
			return Config{}, fmt.Errorf("CLOUDFLARE_DAILY_REQUEST_LIMIT must be a positive integer")
		}
		dailyLimit = parsed
	}

	timeout := DefaultHTTPTimeout
	if raw := strings.TrimSpace(os.Getenv("HTTP_TIMEOUT_SECONDS")); raw != "" {
		secs, err := strconv.ParseFloat(raw, 64)
		if err != nil || secs <= 0 {
			return Config{}, fmt.Errorf("HTTP_TIMEOUT_SECONDS must be positive")
		}
		timeout = time.Duration(secs * float64(time.Second))
	}

	endpoint := strings.TrimSpace(os.Getenv("OTEL_EXPORTER_OTLP_METRICS_ENDPOINT"))
	if endpoint == "" {
		endpoint = DefaultOTLPEndpointURL
	}

	serviceName := strings.TrimSpace(os.Getenv("OTEL_SERVICE_NAME"))
	if serviceName == "" {
		serviceName = DefaultServiceName
	}

	enableStatus := true
	if raw := strings.TrimSpace(os.Getenv("ENABLE_STATUSPAGE")); raw != "" {
		switch strings.ToLower(raw) {
		case "1", "true", "yes", "on":
			enableStatus = true
		case "0", "false", "no", "off":
			enableStatus = false
		default:
			return Config{}, fmt.Errorf("ENABLE_STATUSPAGE must be a boolean")
		}
	}

	return Config{
		CloudflareAPIToken:  token,
		CloudflareAccountID: accountID,
		DailyRequestLimit:   dailyLimit,
		OTLPEndpointURL:     endpoint,
		ServiceName:         serviceName,
		EnableStatuspage:    enableStatus,
		HTTPTimeout:         timeout,
	}, nil
}
