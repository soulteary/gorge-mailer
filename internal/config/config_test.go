package config

import (
	"os"
	"testing"
)

func TestLoadFromEnv_Defaults(t *testing.T) {
	os.Clearenv()
	cfg := LoadFromEnv()

	if cfg.ListenAddr != ":8110" {
		t.Fatalf("expected :8110, got %s", cfg.ListenAddr)
	}
	if cfg.MaxRetries != 250 {
		t.Fatalf("expected 250, got %d", cfg.MaxRetries)
	}
	if cfg.BodyLimit != 524288 {
		t.Fatalf("expected 524288, got %d", cfg.BodyLimit)
	}
	if len(cfg.Mailers) != 0 {
		t.Fatalf("expected 0 mailers, got %d", len(cfg.Mailers))
	}
}

func TestLoadFromEnv_SMTPFromEnv(t *testing.T) {
	os.Clearenv()
	t.Setenv("MAILER_TYPE", "smtp")
	t.Setenv("SMTP_HOST", "mail.example.com")
	t.Setenv("SMTP_PORT", "587")
	t.Setenv("SMTP_USER", "alice")
	t.Setenv("SMTP_PASSWORD", "secret")

	cfg := LoadFromEnv()

	if len(cfg.Mailers) != 1 {
		t.Fatalf("expected 1 mailer, got %d", len(cfg.Mailers))
	}
	m := cfg.Mailers[0]
	if m.Type != "smtp" {
		t.Fatalf("expected smtp, got %s", m.Type)
	}
	if m.Options["host"] != "mail.example.com" {
		t.Fatalf("expected mail.example.com, got %s", m.Options["host"])
	}
	if m.Options["port"] != "587" {
		t.Fatalf("expected 587, got %s", m.Options["port"])
	}
}

func TestLoadFromEnv_JSONConfig(t *testing.T) {
	os.Clearenv()
	t.Setenv("MAILER_CONFIG", `[{"key":"sg","type":"sendgrid","options":{"api-key":"SG.xxx"}}]`)

	cfg := LoadFromEnv()

	if len(cfg.Mailers) != 1 {
		t.Fatalf("expected 1 mailer, got %d", len(cfg.Mailers))
	}
	if cfg.Mailers[0].Type != "sendgrid" {
		t.Fatalf("expected sendgrid, got %s", cfg.Mailers[0].Type)
	}
	if cfg.Mailers[0].Options["api-key"] != "SG.xxx" {
		t.Fatalf("expected SG.xxx, got %s", cfg.Mailers[0].Options["api-key"])
	}
}
