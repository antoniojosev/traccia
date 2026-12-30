package config

import "testing"

func TestLoad(t *testing.T) {
	t.Setenv("TIMEZONE", "America/Caracas")
	t.Setenv("RATE_LIMIT_PER_MINUTE", "not a number")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.TimeZone.String() != "America/Caracas" || cfg.RateLimitPerMinute != 120 || cfg.Port != "8080" {
		t.Errorf("got %+v", cfg)
	}

	t.Setenv("TIMEZONE", "Caracas")
	if _, err := Load(); err == nil {
		t.Error("a misspelled time zone should stop the boot instead of silently meaning UTC")
	}
}
