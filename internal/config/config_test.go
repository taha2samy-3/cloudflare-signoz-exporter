package config

import (
	"os"
	"path/filepath"
	"testing"
)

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

func TestFromEnvReadsVaultSecretsJSONFile(t *testing.T) {
	tmp := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(tmp, []byte(`{"CLOUDFLARE_API_TOKEN":"tok-file","CLOUDFLARE_ACCOUNT_ID":"acc-file"}`), 0o600); err != nil {
		t.Fatalf("write temp secrets file: %v", err)
	}
	t.Setenv("VAULT_SECRETS_FILE", tmp)
	t.Setenv("CLOUDFLARE_API_TOKEN", "")
	t.Setenv("CLOUDFLARE_ACCOUNT_ID", "")

	cfg, err := FromEnv()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.CloudflareAPIToken != "tok-file" || cfg.CloudflareAccountID != "acc-file" {
		t.Fatalf("unexpected credentials from file: %+v", cfg)
	}
}
