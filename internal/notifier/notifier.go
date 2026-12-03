package notifier

import (
	"bytes"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"mime"
	"net"
	"net/http"
	"net/smtp"
	"os"
	"strings"
	"time"

	"github.com/wade6716/check-google-region/internal/config"
)

// StackSummary holds summary metadata for one stack in notifications.
type StackSummary struct {
	Country string `json:"country"`
	IP      string `json:"ip"`
	Source  string `json:"source,omitempty"`
}

// DualStatus summarizes both IPv4 and IPv6 states for alerts and startup notifications.
type DualStatus struct {
	IPv4 StackSummary `json:"ipv4"`
	IPv6 StackSummary `json:"ipv6"`
}

// StackAlertParams configures a stack-level alert notification.
type StackAlertParams struct {
	StackName   string
	OldCountry  string
	NewCountry  string
	PublicIP    string
	Source      string
	IsTest      bool
	DualStatus  *DualStatus
	OldWasError bool
}

// StartupNotificationParams configures the startup initial detection notification.
type StartupNotificationParams struct {
	DualStatus    DualStatus
	CheckV4       bool
	CheckV6       bool
	V4Country     string
	V6Country     string
	V4Available   bool
	V6Available   bool
}

// Notifier dispatches notifications via Email (SMTP SSL/STARTTLS), Telegram, and Webhook.
type Notifier struct {
	Config  config.Config
	Verbose bool

	// Optional hooks for unit testing.
	SendEmailFunc    func(subject, textContent, htmlContent string) bool
	SendTelegramFunc func(text string) bool
	SendWebhookFunc  func(payload map[string]any) bool
	HostnameFunc     func() string
	NowFunc          func() time.Time
}

// NewNotifier creates a Notifier using the provided configuration.
func NewNotifier(cfg config.Config, verbose bool) *Notifier {
	n := &Notifier{
		Config:  cfg,
		Verbose: verbose,
	}
	return n
}

func (n *Notifier) hostname() string {
	if n.HostnameFunc != nil {
		return n.HostnameFunc()
	}
	h, err := os.Hostname()
	if err != nil || h == "" {
		return "unknown"
	}
	return h
}

func (n *Notifier) now() time.Time {
	if n.NowFunc != nil {
		return n.NowFunc()
	}
	return time.Now()
}

// SendStackAlert dispatches a stack region change, detection failure, recovery, or test alert.
func (n *Notifier) SendStackAlert(p StackAlertParams) bool {
	hostname := n.hostname()
	nowStr := n.now().Format("2006-01-02 15:04:05 MST")
	ipDisplay := p.PublicIP
	if ipDisplay == "" {
		ipDisplay = "未知 / 未能获取"
	}
	source := p.Source
	if source == "" {
		source = "YouTube Premium"
	}

	isSentToCN := p.NewCountry == "CN"
	isDetectionFailed := p.NewCountry == ""
	isRecovery := p.OldCountry == "" && p.OldWasError && p.NewCountry != "" && !isSentToCN

	oldDisplay := p.OldCountry
	oldShort := p.OldCountry
	if oldDisplay == "" {
		if p.OldWasError {
			oldDisplay = "未知 (上次检测失败)"
			oldShort = "检测失败"
		} else {
			oldDisplay = "未知 (初次)"
			oldShort = "未知"
		}
	}

	newDisplay := p.NewCountry
	newShort := p.NewCountry
	if newDisplay == "" {
		newDisplay = "未知 (检测失败)"
		newShort = "检测失败"
	}

	var subject, headerTitle, summaryDesc, badgeColor, newTagStyle string
	switch {
	case p.IsTest:
		subject = fmt.Sprintf("【测试】Google 区域检测通知测试 (%s) - %s", p.StackName, hostname)
		headerTitle = fmt.Sprintf("Google 区域监控 - 测试通知 (%s)", p.StackName)
		summaryDesc = "这是一封由 --test-email 触发的测试通知，说明您的通知通道配置有效。"
		badgeColor = "#3182ce"
		newTagStyle = "#c6f6d5; color: #22543d;"
	case isSentToCN:
		subject = fmt.Sprintf("【紧急告警】服务器 %s 被 Google 标记为中国区 (CN)！ - %s", p.StackName, hostname)
		headerTitle = fmt.Sprintf("⚠️ 紧急告警：Google 区域送中 (%s)！", p.StackName)
		summaryDesc = fmt.Sprintf("警告：检测到服务器 %s 出口已被 Google / YouTube 判定为中国大陆地区，请及时排查网络或更换分流出口。", p.StackName)
		badgeColor = "#e53e3e"
		newTagStyle = "#fed7d7; color: #9b2c2c;"
	case isDetectionFailed:
		subject = fmt.Sprintf("【异常】Google 地区检测失败 (%s): %s -> %s - %s", p.StackName, oldShort, newShort, hostname)
		headerTitle = fmt.Sprintf("⚠️ 检测异常：Google 地区检测失败 (%s)", p.StackName)
		summaryDesc = fmt.Sprintf("警告：服务器 %s 未能获取到 Google / YouTube 地区结果（疑似网络抖动或端点超时），待下次检测到新结果时将再次发送通知。", p.StackName)
		badgeColor = "#dd6b20"
		newTagStyle = "#feebc8; color: #9c4221;"
	case isRecovery:
		subject = fmt.Sprintf("【恢复】Google 地区检测恢复 (%s): %s -> %s - %s", p.StackName, oldShort, newShort, hostname)
		headerTitle = fmt.Sprintf("Google 地区检测恢复通知 (%s)", p.StackName)
		summaryDesc = fmt.Sprintf("通知：服务器 %s 在上次检测异常后已重新获取到新的 Google 判定地区结果。", p.StackName)
		badgeColor = "#38a169"
		newTagStyle = "#c6f6d5; color: #22543d;"
	default:
		subject = fmt.Sprintf("【通知】Google 归属地区变更 (%s): %s -> %s - %s", p.StackName, oldShort, newShort, hostname)
		headerTitle = fmt.Sprintf("Google 归属地区变更通知 (%s)", p.StackName)
		summaryDesc = fmt.Sprintf("通知：服务器 %s 对外访问 Google 时识别的国家/地区已发生变更。", p.StackName)
		badgeColor = "#3182ce"
		newTagStyle = "#c6f6d5; color: #22543d;"
	}

	// Plaintext body
	textLines := []string{
		headerTitle,
		strings.Repeat("=", 40),
		summaryDesc,
		"",
		fmt.Sprintf("- 服务器主机名: %s", hostname),
		fmt.Sprintf("- 触发协议栈: %s", p.StackName),
		fmt.Sprintf("- 发生变动 IP: %s", ipDisplay),
		fmt.Sprintf("- 历史判定地区: %s", oldDisplay),
		fmt.Sprintf("- 最新判定地区: %s", newDisplay),
		fmt.Sprintf("- 判定来源端点: %s", source),
		fmt.Sprintf("- 检测时间戳: %s", nowStr),
	}

	dualHTMLRows := ""
	if p.DualStatus != nil {
		v4Country := defaultIfEmpty(p.DualStatus.IPv4.Country, "不可达")
		v4IP := defaultIfEmpty(p.DualStatus.IPv4.IP, "无 IP")
		v6Country := defaultIfEmpty(p.DualStatus.IPv6.Country, "不可达/未配置")
		v6IP := defaultIfEmpty(p.DualStatus.IPv6.IP, "无 IP")

		textLines = append(textLines,
			"",
			"【双栈状态总览】",
			fmt.Sprintf("- IPv4: %s (%s)", v4Country, v4IP),
			fmt.Sprintf("- IPv6: %s (%s)", v6Country, v6IP),
		)

		dualHTMLRows = fmt.Sprintf(`
            <tr><td colspan="2" style="background:#f7fafc;font-weight:bold;padding:8px 12px;color:#4a5568;">当前双栈状态总览</td></tr>
            <tr><td class="label">IPv4 状态</td><td class="value">地区: <b>%s</b> (<code>%s</code>)</td></tr>
            <tr><td class="label">IPv6 状态</td><td class="value">地区: <b>%s</b> (<code>%s</code>)</td></tr>`,
			html.EscapeString(v4Country), html.EscapeString(v4IP),
			html.EscapeString(v6Country), html.EscapeString(v6IP),
		)
	}

	textLines = append(textLines, strings.Repeat("=", 40))
	textContent := strings.Join(textLines, "\n")

	htmlContent := fmt.Sprintf(`<!DOCTYPE html>
<html>
<head>
<meta charset="utf-8">
<style>
  body { font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, sans-serif; background-color: #f7fafc; color: #2d3748; padding: 20px; }
  .card { max-width: 600px; margin: 0 auto; background: #ffffff; border-radius: 8px; border: 1px solid #e2e8f0; overflow: hidden; box-shadow: 0 4px 6px rgba(0,0,0,0.05); }
  .header { background-color: %s; color: #ffffff; padding: 16px 24px; font-size: 18px; font-weight: bold; }
  .body { padding: 24px; }
  .desc { margin-bottom: 20px; font-size: 15px; line-height: 1.6; color: #4a5568; }
  table { width: 100%%; border-collapse: collapse; margin-top: 10px; }
  td { padding: 10px 12px; border-bottom: 1px solid #edf2f7; font-size: 14px; }
  td.label { width: 130px; color: #718096; font-weight: 600; }
  td.value { color: #1a202c; }
  .tag { display: inline-block; padding: 2px 8px; border-radius: 4px; font-weight: bold; font-size: 13px; }
  .tag-old { background-color: #edf2f7; color: #4a5568; }
  .tag-new { background-color: %s }
  .footer { background-color: #f7fafc; border-top: 1px solid #e2e8f0; padding: 12px 24px; font-size: 12px; color: #a0aec0; text-align: center; }
</style>
</head>
<body>
  <div class="card">
    <div class="header">%s</div>
    <div class="body">
      <div class="desc">%s</div>
      <table>
        <tr><td class="label">服务器主机名</td><td class="value"><code>%s</code></td></tr>
        <tr><td class="label">报警协议栈</td><td class="value"><span class="tag" style="background:#edf2f7;">%s</span></td></tr>
        <tr><td class="label">变动公网 IP</td><td class="value"><code>%s</code></td></tr>
        <tr><td class="label">地区变更</td><td class="value"><span class="tag tag-old">%s</span> ➔ <span class="tag tag-new">%s</span></td></tr>
        <tr><td class="label">判定来源</td><td class="value">%s</td></tr>
        <tr><td class="label">检测时间</td><td class="value">%s</td></tr>
        %s
      </table>
    </div>
    <div class="footer">由 check-google-region 双栈监控自动发送</div>
  </div>
</body>
</html>
`,
		badgeColor,
		newTagStyle,
		html.EscapeString(headerTitle),
		html.EscapeString(summaryDesc),
		html.EscapeString(hostname),
		html.EscapeString(p.StackName),
		html.EscapeString(ipDisplay),
		html.EscapeString(oldShort),
		html.EscapeString(newDisplay),
		html.EscapeString(source),
		html.EscapeString(nowStr),
		dualHTMLRows,
	)

	var oldCountryVal any
	if p.OldCountry != "" {
		oldCountryVal = p.OldCountry
	}
	var newCountryVal any
	if p.NewCountry != "" {
		newCountryVal = p.NewCountry
	}
	var ipVal any
	if p.PublicIP != "" {
		ipVal = p.PublicIP
	}

	tgText := fmt.Sprintf("*%s*\n%s\n\n*主机名*: `%s`\n*协议栈*: `%s`\n*IP*: `%s`\n*变更*: `%s` -> `%s`\n*时间*: `%s`",
		headerTitle, summaryDesc, hostname, p.StackName, ipDisplay, oldShort, newDisplay, nowStr)

	webhookPayload := map[string]any{
		"title":               headerTitle,
		"summary":             summaryDesc,
		"hostname":            hostname,
		"stack":               p.StackName,
		"ip":                  ipVal,
		"old_country":         oldCountryVal,
		"new_country":         newCountryVal,
		"timestamp":           nowStr,
		"is_sent_to_cn":       isSentToCN,
		"is_detection_failed": isDetectionFailed,
		"is_recovery":         isRecovery,
		"dual_status":         p.DualStatus,
	}

	return n.dispatchAll(subject, textContent, htmlContent, tgText, webhookPayload, p.IsTest)
}

// SendStartupNotification sends a single unified dual-stack startup detection report.
func (n *Notifier) SendStartupNotification(p StartupNotificationParams) bool {
	hostname := n.hostname()
	nowStr := n.now().Format("2006-01-02 15:04:05 MST")

	v4Country := defaultIfEmpty(p.DualStatus.IPv4.Country, "不可达")
	v4IP := defaultIfEmpty(p.DualStatus.IPv4.IP, "无")
	v4Source := defaultIfEmpty(p.DualStatus.IPv4.Source, "none")

	v6Country := defaultIfEmpty(p.DualStatus.IPv6.Country, "不可达/未配置")
	v6IP := defaultIfEmpty(p.DualStatus.IPv6.IP, "无")
	v6Source := defaultIfEmpty(p.DualStatus.IPv6.Source, "none")

	hasCN := (p.CheckV4 && p.V4Country == "CN") || (p.CheckV6 && p.V6Country == "CN")
	hasError := (p.CheckV4 && p.V4Available && p.V4Country == "") || (p.CheckV6 && p.V6Available && p.V6Country == "")
	anyAvailable := (p.CheckV4 && p.V4Available) || (p.CheckV6 && p.V6Available)

	var briefParts []string
	if p.CheckV4 && p.V4Available {
		briefParts = append(briefParts, fmt.Sprintf("IPv4: %s", defaultIfEmpty(p.V4Country, "检测失败")))
	}
	if p.CheckV6 && p.V6Available {
		briefParts = append(briefParts, fmt.Sprintf("IPv6: %s", defaultIfEmpty(p.V6Country, "检测失败")))
	}
	statusBrief := "双栈不可达"
	if len(briefParts) > 0 {
		statusBrief = strings.Join(briefParts, " / ")
	}

	var subject, headerTitle, summaryDesc, badgeColor string
	switch {
	case hasCN:
		subject = fmt.Sprintf("【启动告警】Google 区域监控已启动，检测到中国区 (CN)！(%s) - %s", statusBrief, hostname)
		headerTitle = "⚠️ 启动告警：Google 区域监控已启动 (检测到 CN)"
		summaryDesc = "监控程序已启动并完成首次检测，检测到当前存在被 Google / YouTube 判定为中国大陆地区 (CN) 的出口，请及时排查！"
		badgeColor = "#e53e3e"
	case hasError || !anyAvailable:
		subject = fmt.Sprintf("【启动通知】Google 区域监控已启动 (%s) - %s", statusBrief, hostname)
		headerTitle = "⚠️ Google 区域监控已启动（首次检测异常）"
		summaryDesc = "监控程序已启动并完成首次检测，部分或全部协议栈未能获取到地区结果（疑似网络抖动），待下次检测到新结果时将再次发送通知。"
		badgeColor = "#dd6b20"
	default:
		subject = fmt.Sprintf("【启动通知】Google 区域监控已启动 (%s) - %s", statusBrief, hostname)
		headerTitle = "Google 区域监控已启动"
		summaryDesc = "监控程序已启动并完成首次地区检测，当前状态如下："
		badgeColor = "#3182ce"
	}

	textLines := []string{
		headerTitle,
		strings.Repeat("=", 40),
		summaryDesc,
		"",
		fmt.Sprintf("- 服务器主机名: %s", hostname),
		fmt.Sprintf("- 检测时间戳: %s", nowStr),
		"",
		"【双栈状态总览】",
		fmt.Sprintf("- IPv4: %s (%s) [来源: %s]", v4Country, v4IP, v4Source),
		fmt.Sprintf("- IPv6: %s (%s) [来源: %s]", v6Country, v6IP, v6Source),
		strings.Repeat("=", 40),
	}
	textContent := strings.Join(textLines, "\n")

	htmlContent := fmt.Sprintf(`<!DOCTYPE html>
<html>
<head>
<meta charset="utf-8">
<style>
  body { font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, sans-serif; background-color: #f7fafc; color: #2d3748; padding: 20px; }
  .card { max-width: 600px; margin: 0 auto; background: #ffffff; border-radius: 8px; border: 1px solid #e2e8f0; overflow: hidden; box-shadow: 0 4px 6px rgba(0,0,0,0.05); }
  .header { background-color: %s; color: #ffffff; padding: 16px 24px; font-size: 18px; font-weight: bold; }
  .body { padding: 24px; }
  .desc { margin-bottom: 20px; font-size: 15px; line-height: 1.6; color: #4a5568; }
  table { width: 100%%; border-collapse: collapse; margin-top: 10px; }
  td { padding: 10px 12px; border-bottom: 1px solid #edf2f7; font-size: 14px; }
  td.label { width: 130px; color: #718096; font-weight: 600; }
  td.value { color: #1a202c; }
  .footer { background-color: #f7fafc; border-top: 1px solid #e2e8f0; padding: 12px 24px; font-size: 12px; color: #a0aec0; text-align: center; }
</style>
</head>
<body>
  <div class="card">
    <div class="header">%s</div>
    <div class="body">
      <div class="desc">%s</div>
      <table>
        <tr><td class="label">服务器主机名</td><td class="value"><code>%s</code></td></tr>
        <tr><td class="label">检测时间</td><td class="value">%s</td></tr>
        <tr><td colspan="2" style="background:#f7fafc;font-weight:bold;padding:8px 12px;color:#4a5568;">当前双栈状态总览</td></tr>
        <tr><td class="label">IPv4 状态</td><td class="value">地区: <b>%s</b> (<code>%s</code>) / 来源: %s</td></tr>
        <tr><td class="label">IPv6 状态</td><td class="value">地区: <b>%s</b> (<code>%s</code>) / 来源: %s</td></tr>
      </table>
    </div>
    <div class="footer">由 check-google-region 双栈监控自动发送</div>
  </div>
</body>
</html>
`,
		badgeColor,
		html.EscapeString(headerTitle),
		html.EscapeString(summaryDesc),
		html.EscapeString(hostname),
		html.EscapeString(nowStr),
		html.EscapeString(v4Country), html.EscapeString(v4IP), html.EscapeString(v4Source),
		html.EscapeString(v6Country), html.EscapeString(v6IP), html.EscapeString(v6Source),
	)

	tgText := fmt.Sprintf("*%s*\n%s\n\n*主机名*: `%s`\n*IPv4*: `%s` (`%s`)\n*IPv6*: `%s` (`%s`)\n*时间*: `%s`",
		headerTitle, summaryDesc, hostname, v4Country, v4IP, v6Country, v6IP, nowStr)

	webhookPayload := map[string]any{
		"event":               "startup",
		"title":               headerTitle,
		"summary":             summaryDesc,
		"hostname":            hostname,
		"timestamp":           nowStr,
		"is_sent_to_cn":       hasCN,
		"is_detection_failed": hasError || !anyAvailable,
		"dual_status":         p.DualStatus,
	}

	return n.dispatchAll(subject, textContent, htmlContent, tgText, webhookPayload, false)
}

func (n *Notifier) dispatchAll(subject, textContent, htmlContent, tgText string, webhookPayload map[string]any, isTest bool) bool {
	success := true

	// 1. Email
	if n.IsEmailConfigured() {
		if isTest {
			fmt.Printf("[*] 正在尝试连接 %s:%d 发送测试邮件...\n", n.Config.SMTPServer, n.Config.SMTPPort)
		}
		emailFn := n.SendEmailFunc
		if emailFn == nil {
			emailFn = n.sendEmail
		}
		mailOK := emailFn(subject, textContent, htmlContent)
		success = success && mailOK
	} else {
		if isTest {
			fmt.Println("[!] 尚未配置有效的发件人或接收人邮箱，请先在 .env 或环境变量中配置 SMTP_USER 和 RECEIVER_EMAIL。")
			success = false
		} else if n.Verbose {
			fmt.Println("[*] 未配置有效的 SMTP 发件人或接收人，跳过邮件发送。")
		}
	}

	// 2. Telegram
	if n.Config.TelegramBotToken != "" && n.Config.TelegramChatID != "" {
		tgFn := n.SendTelegramFunc
		if tgFn == nil {
			tgFn = n.sendTelegram
		}
		tgOK := tgFn(tgText)
		success = success && tgOK
	}

	// 3. Webhook
	if n.Config.WebhookURL != "" {
		whFn := n.SendWebhookFunc
		if whFn == nil {
			whFn = n.sendWebhook
		}
		whOK := whFn(webhookPayload)
		success = success && whOK
	}

	return success
}

// IsEmailConfigured checks if SMTP credentials appear to be set by the user.
func (n *Notifier) IsEmailConfigured() bool {
	return n.Config.SMTPServer != "" &&
		n.Config.SMTPUser != "" &&
		n.Config.SMTPUser != "your_email@qq.com" &&
		n.Config.ReceiverEmail != "" &&
		n.Config.ReceiverEmail != "target@example.com"
}

func (n *Notifier) buildMIMEMessage(subject, textContent, htmlContent string) []byte {
	boundary := fmt.Sprintf("====check_google_region_%d====", n.now().UnixNano())
	encodedSubject := mime.BEncoding.Encode("utf-8", subject)
	fromHeader := fmt.Sprintf("%s <%s>", mime.BEncoding.Encode("utf-8", "Google Region Monitor"), n.Config.SMTPUser)

	var buf bytes.Buffer
	fmt.Fprintf(&buf, "From: %s\r\n", fromHeader)
	fmt.Fprintf(&buf, "To: %s\r\n", n.Config.ReceiverEmail)
	fmt.Fprintf(&buf, "Subject: %s\r\n", encodedSubject)
	fmt.Fprintf(&buf, "MIME-Version: 1.0\r\n")
	fmt.Fprintf(&buf, "Content-Type: multipart/alternative; boundary=\"%s\"\r\n", boundary)
	fmt.Fprintf(&buf, "\r\n")

	// Plaintext part
	fmt.Fprintf(&buf, "--%s\r\n", boundary)
	fmt.Fprintf(&buf, "Content-Type: text/plain; charset=\"utf-8\"\r\n")
	fmt.Fprintf(&buf, "Content-Transfer-Encoding: base64\r\n\r\n")
	buf.WriteString(wrapBase64(base64.StdEncoding.EncodeToString([]byte(textContent))))
	fmt.Fprintf(&buf, "\r\n")

	// HTML part
	fmt.Fprintf(&buf, "--%s\r\n", boundary)
	fmt.Fprintf(&buf, "Content-Type: text/html; charset=\"utf-8\"\r\n")
	fmt.Fprintf(&buf, "Content-Transfer-Encoding: base64\r\n\r\n")
	buf.WriteString(wrapBase64(base64.StdEncoding.EncodeToString([]byte(htmlContent))))
	fmt.Fprintf(&buf, "\r\n")

	fmt.Fprintf(&buf, "--%s--\r\n", boundary)
	return buf.Bytes()
}

func wrapBase64(s string) string {
	const lineLen = 76
	if len(s) <= lineLen {
		return s + "\r\n"
	}
	var b strings.Builder
	for i := 0; i < len(s); i += lineLen {
		end := i + lineLen
		if end > len(s) {
			end = len(s)
		}
		b.WriteString(s[i:end])
		b.WriteString("\r\n")
	}
	return b.String()
}

func (n *Notifier) sendEmail(subject, textContent, htmlContent string) bool {
	msg := n.buildMIMEMessage(subject, textContent, htmlContent)
	addr := net.JoinHostPort(n.Config.SMTPServer, fmt.Sprintf("%d", n.Config.SMTPPort))

	tlsCfg := &tls.Config{
		ServerName:         n.Config.SMTPServer,
		InsecureSkipVerify: n.Config.InsecureSSL, //nolint:gosec // user opt-in via --insecure / INSECURE_SSL
	}

	var client *smtp.Client
	var err error

	dialer := &net.Dialer{Timeout: 15 * time.Second}
	if n.Config.SMTPPort == 465 {
		conn, dialErr := tls.DialWithDialer(dialer, "tcp", addr, tlsCfg)
		if dialErr != nil {
			fmt.Printf("[!] 邮件发送失败: %v\n", dialErr)
			return false
		}
		client, err = smtp.NewClient(conn, n.Config.SMTPServer)
		if err != nil {
			_ = conn.Close()
			fmt.Printf("[!] 邮件发送失败: %v\n", err)
			return false
		}
	} else {
		conn, dialErr := dialer.Dial("tcp", addr)
		if dialErr != nil {
			fmt.Printf("[!] 邮件发送失败: %v\n", dialErr)
			return false
		}
		client, err = smtp.NewClient(conn, n.Config.SMTPServer)
		if err != nil {
			_ = conn.Close()
			fmt.Printf("[!] 邮件发送失败: %v\n", err)
			return false
		}
		if err = client.StartTLS(tlsCfg); err != nil {
			_ = client.Close()
			fmt.Printf("[!] 邮件发送失败: %v\n", err)
			return false
		}
	}
	defer func() {
		_ = client.Quit()
	}()

	if ok, mech := client.Extension("AUTH"); ok {
		var auth smtp.Auth
		upperMech := strings.ToUpper(mech)
		if strings.Contains(upperMech, "PLAIN") {
			auth = smtp.PlainAuth("", n.Config.SMTPUser, n.Config.SMTPPass, n.Config.SMTPServer)
		} else if strings.Contains(upperMech, "LOGIN") {
			auth = &loginAuth{username: n.Config.SMTPUser, password: n.Config.SMTPPass}
		} else {
			auth = smtp.PlainAuth("", n.Config.SMTPUser, n.Config.SMTPPass, n.Config.SMTPServer)
		}
		if err = client.Auth(auth); err != nil {
			fmt.Printf("[!] 邮件发送失败: %v\n", err)
			return false
		}
	}

	if err = client.Mail(n.Config.SMTPUser); err != nil {
		fmt.Printf("[!] 邮件发送失败: %v\n", err)
		return false
	}
	if err = client.Rcpt(n.Config.ReceiverEmail); err != nil {
		fmt.Printf("[!] 邮件发送失败: %v\n", err)
		return false
	}
	wc, err := client.Data()
	if err != nil {
		fmt.Printf("[!] 邮件发送失败: %v\n", err)
		return false
	}
	if _, err = wc.Write(msg); err != nil {
		_ = wc.Close()
		fmt.Printf("[!] 邮件发送失败: %v\n", err)
		return false
	}
	if err = wc.Close(); err != nil {
		fmt.Printf("[!] 邮件发送失败: %v\n", err)
		return false
	}

	fmt.Printf("[OK] 报警邮件已成功发送至 %s\n", n.Config.ReceiverEmail)
	return true
}

func (n *Notifier) sendTelegram(text string) bool {
	apiURL := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", n.Config.TelegramBotToken)
	body, err := json.Marshal(map[string]string{
		"chat_id":    n.Config.TelegramChatID,
		"text":       text,
		"parse_mode": "Markdown",
	})
	if err != nil {
		fmt.Printf("[!] Telegram 推送失败: %v\n", err)
		return false
	}

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Post(apiURL, "application/json", bytes.NewReader(body))
	if err != nil {
		fmt.Printf("[!] Telegram 推送失败: %v\n", err)
		return false
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusOK {
		fmt.Println("[OK] Telegram 告警推送成功")
		return true
	}
	fmt.Printf("[!] Telegram 推送失败: HTTP %d\n", resp.StatusCode)
	return false
}

func (n *Notifier) sendWebhook(payload map[string]any) bool {
	body, err := json.Marshal(payload)
	if err != nil {
		fmt.Printf("[!] Webhook 推送失败: %v\n", err)
		return false
	}

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Post(n.Config.WebhookURL, "application/json", bytes.NewReader(body))
	if err != nil {
		fmt.Printf("[!] Webhook 推送失败: %v\n", err)
		return false
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		fmt.Println("[OK] Webhook 告警推送成功")
		return true
	}
	fmt.Printf("[!] Webhook 推送失败: HTTP %d\n", resp.StatusCode)
	return false
}

// loginAuth implements SMTP AUTH LOGIN for servers that do not advertise PLAIN.
type loginAuth struct {
	username string
	password string
}

func (a *loginAuth) Start(_ *smtp.ServerInfo) (string, []byte, error) {
	return "LOGIN", []byte{}, nil
}

func (a *loginAuth) Next(fromServer []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	prompt := strings.ToLower(strings.TrimSpace(string(fromServer)))
	switch {
	case strings.Contains(prompt, "username"):
		return []byte(a.username), nil
	case strings.Contains(prompt, "password"):
		return []byte(a.password), nil
	default:
		return nil, errors.New("unexpected SMTP LOGIN challenge: " + string(fromServer))
	}
}

func defaultIfEmpty(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}
