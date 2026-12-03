# check-google-region

<p align="center">
  <a href="https://github.com/wade6716/check-google-region/actions/workflows/ci.yml">
    <img src="https://img.shields.io/github/actions/workflow/status/wade6716/check-google-region/ci.yml?branch=main&label=CI&logo=github" alt="CI Status">
  </a>
  <a href="https://go.dev/">
    <img src="https://img.shields.io/badge/Go-1.24%2B-00ADD8.svg?logo=go" alt="Go Version">
  </a>
  <a href="LICENSE">
    <img src="https://img.shields.io/badge/License-MIT-green.svg?logo=opensourceinitiative" alt="License: MIT">
  </a>
  <a href="https://github.com/wade6716/check-google-region/releases">
    <img src="https://img.shields.io/github/v/release/wade6716/check-google-region?color=orange" alt="Release">
  </a>
</p>

<p align="center">
  <b>Ultra-lightweight, reliable monitor for Google/YouTube geolocation changes and China (CN) IP lockouts.</b><br>
  Zero-Dependency Go · Single Static Binary · Adaptive Email (SSL/STARTTLS) · Tiny Docker Image · Debounce & Recovery Alerts · Startup Report
</p>

<p align="center">
  <a href="README.md">简体中文</a> | <a href="README_EN.md">English</a>
</p>

---

## ✨ Features

- 🌐 **Independent Dual-Stack (IPv4 / IPv6) Detection**: Natively dials `tcp4` / `tcp6` to independently probe IPv4 and IPv6 egress public IPs and Google geo-regions, precisely pinpointing which stack changed or got locked to CN.
- 🛡️ **Accurate Detection with Cross-Verification**: Queries YouTube Premium endpoints for `countryCode`/`INNERTUBE_CONTEXT_GL`/`GL` tokens and cross-verifies against Google search redirects to accurately catch CN lockouts.
- 🔍 **Public IP Association**: Automatically resolves and records current egress public IPs alongside region changes for fast VPS/proxy troubleshooting.
- ⏱️ **Debounce Verification & Recovery Alerts**: Double-checks after a 3-second delay upon detecting a change to filter transient jitter; if network jitter causes a detection-failure alert, a recovery notification is also sent once the next valid region is detected.
- 🔔 **Startup Detection Notification**: Automatically completes a detection cycle and sends a unified startup report when the daemon starts (or on first run with no persisted state).
- ✉️ **Adaptive SMTP Emailing**:
  - Port `465`: Direct `SMTP_SSL` (e.g. QQ, 163);
  - Port `587` / `25`: Automatically upgraded via `STARTTLS` (compatible with Gmail, Outlook, Amazon SES), supporting both `PLAIN` and `LOGIN` authentication.
- 🎨 **Responsive HTML & Plaintext Alerts**: Clean, responsive HTML notification cards paired with readable plaintext summaries containing hostnames, public IP, timestamps, and detection source.
- 📲 **Multi-Channel Push**: Extensible support for Telegram Bot and generic JSON Webhooks (Discord, Slack, Feishu, DingTalk, Bark).
- 💾 **Atomic File I/O & Backward Compatibility**: Employs atomic temp-file swapping (`os.Rename`) to guard against corruption while seamlessly loading legacy JSON and plain-text state files.
- 🚀 **Versatile Deployment**: Single static binary, Crontab CLI, native `--daemon` loop with graceful SIGINT/SIGTERM handling, ultra-small Alpine Docker image, and Systemd service template.
- 🪶 **Zero External Dependencies**: Built entirely with the Go standard library.

---

## 🖥️ Quick Start

### 1. Install via `go install` or Build from Source
```bash
# Install directly
go install github.com/wade6716/check-google-region/cmd/check-google-region@latest

# Or build locally
git clone https://github.com/wade6716/check-google-region.git
cd check-google-region
go build -trimpath -ldflags="-s -w" -o check-google-region ./cmd/check-google-region
```

### 2. Common Commands
```bash
# Check current region and egress IP (Dry Run)
./check-google-region --check

# View cached state
./check-google-region --status

# Test notification channel
./check-google-region --test-email

# View help
./check-google-region --help
```

---

## 🛠️ CLI Options

```text
Usage: check-google-region [OPTIONS]

Options:
  -c, --check          Detect and print current region & public IP without saving or alerting (Dry Run)
  -4, --ipv4-only      Only detect IPv4 stack
  -6, --ipv6-only      Only detect IPv6 stack
  -t, --test-email     Send a test notification to verify SMTP / Webhook setup
  -s, --status         Inspect locally cached status and last check time
  -f, --force          Force alert notification and state refresh regardless of changes
  -d, --daemon         Run continuously in daemon mode (ideal for Docker / standalone VPS)
  -i, --interval SEC   Interval between checks in daemon mode (default: 3600s / 1 hour, supports env CHECK_INTERVAL / INTERVAL)
  -p, --proxy URL      Specify proxy URL for detection (e.g. http://127.0.0.1:7890)
      --insecure       Bypass SSL certificate verification
  -v, --verbose        Enable verbose debug logging
  -h, --help           Show help message and exit
```

---

## ⚙️ Configuration

Create a `.env` file in the working directory (see [.env.example](.env.example)) or configure via environment variables:

| Variable | Default | Description |
| :--- | :--- | :--- |
| `STATE_FILE` | Linux: `/var/tmp/last_google_country.json`<br>Windows: `%TEMP%\last_google_country.json` | Path to persistent state file |
| `SMTP_SERVER` | `smtp.qq.com` | SMTP server address |
| `SMTP_PORT` | `465` | SMTP port (465 SSL, 587 STARTTLS) |
| `SMTP_USER` | `your_email@qq.com` | Sender email address |
| `SMTP_PASS` | `your_smtp_auth_token` | SMTP password or app-specific password |
| `RECEIVER_EMAIL` | `target@example.com` | Destination alert email address |
| `HTTP_PROXY` | empty | Proxy URL (e.g. `http://127.0.0.1:7890`) |
| `INSECURE_SSL` | `false` | Disable SSL certificate verification if `true` |
| `TELEGRAM_BOT_TOKEN` | empty | Telegram Bot token (optional) |
| `TELEGRAM_CHAT_ID` | empty | Telegram Chat ID (optional) |
| `WEBHOOK_URL` | empty | Generic JSON Webhook URL (optional) |
| `DAEMON_MODE` | `false` | Run continuously in daemon mode |
| `CHECK_INTERVAL` / `INTERVAL` | `3600` | Loop interval in seconds for daemon mode (default 1 hour) |

---

## 🚢 Deployment Guides

### Option 1: Docker (Recommended)

Run as an isolated, persistent container using the official prebuilt multi-arch image (AMD64 & ARM64):

> 💡 **Tip**: To detect host IPv6 in Docker, add `--net=host` (or set `network_mode: "host"` in compose).

```bash
docker run -d \
  --name check-google-region \
  --restart unless-stopped \
  --net=host \
  --env-file .env \
  -v region_data:/var/tmp \
  ghcr.io/wade6716/check-google-region:latest
```

Or start with Docker Compose:

```bash
docker compose up -d
```

### Option 2: Linux Crontab

Place the compiled binary at `/usr/local/bin/check-google-region`:

```cron
# Run every 10 minutes
*/10 * * * * cd /opt/check_google_region && /usr/local/bin/check-google-region >> /var/log/check_google_region.log 2>&1
```

### Option 3: Systemd Service

Copy [deploy/check-google-region.service](deploy/check-google-region.service) to `/etc/systemd/system/`:

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now check-google-region
sudo journalctl -u check-google-region -f
```

---

## 🧪 Testing

Run the Go unit test suite:

```bash
go vet ./...
go test -v ./...
```

---

## 📄 License

Distributed under the [MIT License](LICENSE). Contributions and PRs are welcome!
