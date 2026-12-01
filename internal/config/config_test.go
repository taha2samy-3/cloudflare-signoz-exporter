package config

import "testing"

func TestFromEnvDefaultsAndValidation(t *testing.T) {
	t.Setenv("CLOUDFLARE_API_TOKEN", "")
	t.Setenv("CLOUDFLARE_ACCOUNT_ID", "acc-123")
	if _, err := FromEnv(); err == nil {
		t.Fatal("expected error when CLOUDFLARE_API_TOKEN is missing")
	}

	t.Setenv("CLOUDFLARE_API_TOKEN", "tok-abc")
	t.Setenv("CLOUDFLARE_ACCOUNT_ID", "acc-123")
	t.Setenv("CLOUDFLARE_DAILY_REQUEST_LIMIT", "")
	t.Setenv("ENABLE_STATUSPAGE", "")

	cfg, err := FromEnv()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.DailyRequestLimit != DefaultDailyRequestLimit {
		t.Fatalf("expected default limit %d, got %d", DefaultDailyRequestLimit, cfg.DailyRequestLimit)
	}
	if !cfg.EnableStatuspage {
		t.Fatal("expected EnableStatuspage true by default")
	}
}

func TestFromEnvInvalidValues(t *testing.T) {
	t.Setenv("CLOUDFLARE_API_TOKEN", "tok-abc")
	t.Setenv("CLOUDFLARE_ACCOUNT_ID", "acc-123")
	t.Setenv("CLOUDFLARE_DAILY_REQUEST_LIMIT", "-5")
	if _, err := FromEnv(); err == nil {
		t.Fatal("expected error for negative daily limit")
	}
}
