package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultConfig(t *testing.T) {
	t.Setenv("CHECK_INTERVAL", "")
	t.Setenv("INTERVAL", "")
	t.Setenv("SMTP_PORT", "")
	t.Setenv("INSECURE_SSL", "")
	t.Setenv("DAEMON_MODE", "")

	cfg := FromEnv()
	if cfg.StateFile == "" {
		t.Fatal("expected non-empty default state file")
	}
	if cfg.SMTPPort != 465 {
		t.Fatalf("expected SMTPPort 465, got %d", cfg.SMTPPort)
	}
	if cfg.InsecureSSL {
		t.Fatal("expected InsecureSSL to be false by default")
	}
	if cfg.Interval != 3600 {
		t.Fatalf("expected Interval 3600, got %d", cfg.Interval)
	}
	if cfg.DaemonMode {
		t.Fatal("expected DaemonMode to be false by default")
	}
}

func TestIntervalEnv(t *testing.T) {
	t.Setenv("CHECK_INTERVAL", "1800")
	cfg := FromEnv()
	if cfg.Interval != 1800 {
		t.Fatalf("expected Interval 1800, got %d", cfg.Interval)
	}
}

func TestLoadDotEnv(t *testing.T) {
	dir := t.TempDir()
	envPath := filepath.Join(dir, ".env")
	content := "# comment line\nTEST_KEY_CUSTOM_ENV=custom_value_123\nTEST_QUOTED_VAL=\"quoted\"\nTEST_EXISTING=from_file\n"
	if err := os.WriteFile(envPath, []byte(content), 0o644); err != nil {
		t.Fatalf("failed to write temp .env: %v", err)
	}

	t.Setenv("TEST_EXISTING", "from_env")
	_ = os.Unsetenv("TEST_KEY_CUSTOM_ENV")
	_ = os.Unsetenv("TEST_QUOTED_VAL")
	t.Cleanup(func() {
		_ = os.Unsetenv("TEST_KEY_CUSTOM_ENV")
		_ = os.Unsetenv("TEST_QUOTED_VAL")
	})

	LoadDotEnv(envPath)

	if got := os.Getenv("TEST_KEY_CUSTOM_ENV"); got != "custom_value_123" {
		t.Fatalf("expected custom_value_123, got %q", got)
	}
	if got := os.Getenv("TEST_QUOTED_VAL"); got != "quoted" {
		t.Fatalf("expected quoted, got %q", got)
	}
	if got := os.Getenv("TEST_EXISTING"); got != "from_env" {
		t.Fatalf("existing env should not be overwritten, got %q", got)
	}
}
