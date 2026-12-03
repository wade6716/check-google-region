package config

import (
	"bufio"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// Config holds all runtime settings for check-google-region.
type Config struct {
	StateFile        string
	SMTPServer       string
	SMTPPort         int
	SMTPUser         string
	SMTPPass         string
	ReceiverEmail    string
	InsecureSSL      bool
	Proxy            string
	TelegramBotToken string
	TelegramChatID   string
	WebhookURL       string
	Interval         int
	DaemonMode       bool
}

// LoadDotEnv reads a .env file without external dependencies.
// It never overwrites environment variables that are already set.
func LoadDotEnv(dotenvPath string) {
	if dotenvPath == "" {
		dotenvPath = ".env"
	}
	f, err := os.Open(dotenvPath)
	if err != nil {
		return
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)
		val = strings.Trim(val, `"'`)
		if key == "" {
			continue
		}
		if _, exists := os.LookupEnv(key); !exists {
			_ = os.Setenv(key, val)
		}
	}
}

// DefaultStateFile returns the platform-aware default state cache path.
func DefaultStateFile() string {
	if runtime.GOOS == "windows" {
		return filepath.Join(os.TempDir(), "last_google_country.json")
	}
	return "/var/tmp/last_google_country.json"
}

// FromEnv constructs Config from current environment variables with defaults.
func FromEnv() Config {
	rawInterval := firstNonEmpty(os.Getenv("CHECK_INTERVAL"), os.Getenv("INTERVAL"), "3600")
	intervalVal, err := strconv.Atoi(rawInterval)
	if err != nil || intervalVal <= 0 {
		intervalVal = 3600
	}

	smtpPort, err := strconv.Atoi(envOrDefault("SMTP_PORT", "465"))
	if err != nil || smtpPort <= 0 {
		smtpPort = 465
	}

	proxy := firstNonEmpty(
		os.Getenv("HTTP_PROXY"),
		os.Getenv("HTTPS_PROXY"),
		os.Getenv("ALL_PROXY"),
	)

	return Config{
		StateFile:        envOrDefault("STATE_FILE", DefaultStateFile()),
		SMTPServer:       envOrDefault("SMTP_SERVER", "smtp.qq.com"),
		SMTPPort:         smtpPort,
		SMTPUser:         envOrDefault("SMTP_USER", "your_email@qq.com"),
		SMTPPass:         envOrDefault("SMTP_PASS", "your_smtp_auth_token"),
		ReceiverEmail:    envOrDefault("RECEIVER_EMAIL", "target@example.com"),
		InsecureSSL:      parseBoolEnv("INSECURE_SSL"),
		Proxy:            proxy,
		TelegramBotToken: os.Getenv("TELEGRAM_BOT_TOKEN"),
		TelegramChatID:   os.Getenv("TELEGRAM_CHAT_ID"),
		WebhookURL:       os.Getenv("WEBHOOK_URL"),
		Interval:         intervalVal,
		DaemonMode:       parseBoolEnv("DAEMON_MODE"),
	}
}

func envOrDefault(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func parseBoolEnv(key string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "true", "1", "yes":
		return true
	default:
		return false
	}
}
