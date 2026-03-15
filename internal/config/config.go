package config

import (
	"encoding/json"
	"os"
	"strconv"
)

type Config struct {
	ListenAddr   string       `json:"listenAddr"`
	ServiceToken string       `json:"serviceToken"`
	Mailers      []MailerSpec `json:"mailers"`
	MaxRetries   int          `json:"maxRetries"`
	RetryWaitSec int          `json:"retryWaitSec"`
	BodyLimit    int          `json:"bodyLimit"`
}

type MailerSpec struct {
	Key      string            `json:"key"`
	Type     string            `json:"type"`
	Priority int               `json:"priority,omitempty"`
	Options  map[string]string `json:"options,omitempty"`
}

func LoadFromEnv() *Config {
	cfg := &Config{
		ListenAddr:   envStr("LISTEN_ADDR", ":8110"),
		ServiceToken: envStr("SERVICE_TOKEN", ""),
		MaxRetries:   envInt("MAX_RETRIES", 250),
		RetryWaitSec: envInt("RETRY_WAIT", 15),
		BodyLimit:    envInt("BODY_LIMIT", 524288),
	}

	if raw := os.Getenv("MAILER_CONFIG"); raw != "" {
		_ = json.Unmarshal([]byte(raw), &cfg.Mailers)
	}

	if cfg.Mailers == nil {
		cfg.Mailers = buildMailerFromEnv()
	}

	return cfg
}

func LoadFromFile(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	cfg := &Config{
		ListenAddr:   ":8110",
		ServiceToken: envStr("SERVICE_TOKEN", ""),
		MaxRetries:   250,
		RetryWaitSec: 15,
		BodyLimit:    524288,
	}
	if err := json.Unmarshal(data, cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

func buildMailerFromEnv() []MailerSpec {
	t := envStr("MAILER_TYPE", "")
	if t == "" {
		return nil
	}
	spec := MailerSpec{
		Key:     envStr("MAILER_KEY", "default"),
		Type:    t,
		Options: make(map[string]string),
	}
	for _, kv := range [][2]string{
		{"host", "SMTP_HOST"},
		{"port", "SMTP_PORT"},
		{"user", "SMTP_USER"},
		{"password", "SMTP_PASSWORD"},
		{"protocol", "SMTP_PROTOCOL"},
		{"access-key", "MAILER_ACCESS_KEY"},
		{"secret-key", "MAILER_SECRET_KEY"},
		{"region", "MAILER_REGION"},
		{"endpoint", "MAILER_ENDPOINT"},
		{"api-key", "MAILER_API_KEY"},
		{"domain", "MAILER_DOMAIN"},
		{"api-hostname", "MAILER_API_HOSTNAME"},
		{"access-token", "MAILER_ACCESS_TOKEN"},
		{"from-number", "MAILER_FROM_NUMBER"},
		{"account-sid", "MAILER_ACCOUNT_SID"},
		{"auth-token", "MAILER_AUTH_TOKEN"},
	} {
		if v := os.Getenv(kv[1]); v != "" {
			spec.Options[kv[0]] = v
		}
	}
	return []MailerSpec{spec}
}

func envStr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		n, err := strconv.Atoi(v)
		if err == nil {
			return n
		}
	}
	return fallback
}
