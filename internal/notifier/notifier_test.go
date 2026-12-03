package notifier

import (
	"strings"
	"testing"

	"github.com/wade6716/check-google-region/internal/config"
)

func makeTestNotifier(onEmail func(subject, text, html string) bool) *Notifier {
	cfg := config.Config{
		StateFile:     "/tmp/test.json",
		SMTPServer:    "smtp.example.com",
		SMTPPort:      465,
		SMTPUser:      "test@example.com",
		SMTPPass:      "password",
		ReceiverEmail: "receiver@example.com",
	}
	n := NewNotifier(cfg, false)
	n.SendEmailFunc = onEmail
	n.HostnameFunc = func() string { return "test-host" }
	return n
}

func TestSendAlertEmailCalledCN(t *testing.T) {
	var gotSubject, gotText, gotHTML string
	called := 0
	n := makeTestNotifier(func(subject, text, html string) bool {
		called++
		gotSubject, gotText, gotHTML = subject, text, html
		return true
	})

	ok := n.SendStackAlert(StackAlertParams{
		StackName:  "IPv4",
		OldCountry: "US",
		NewCountry: "CN",
		PublicIP:   "1.2.3.4",
		Source:     "YouTube",
	})
	if !ok || called != 1 {
		t.Fatalf("expected email sent once, ok=%v called=%d", ok, called)
	}
	if !strings.Contains(gotSubject, "CN") {
		t.Fatalf("expected CN in subject, got %q", gotSubject)
	}
	if !strings.Contains(gotText, "1.2.3.4") || !strings.Contains(gotHTML, "1.2.3.4") {
		t.Fatalf("expected IP 1.2.3.4 in email body")
	}
}

func TestSendStackAlertDetectionFailure(t *testing.T) {
	var gotSubject, gotText, gotHTML string
	n := makeTestNotifier(func(subject, text, html string) bool {
		gotSubject, gotText, gotHTML = subject, text, html
		return true
	})

	ok := n.SendStackAlert(StackAlertParams{
		StackName:  "IPv4",
		OldCountry: "US",
		NewCountry: "",
		PublicIP:   "1.2.3.4",
		Source:     "none",
	})
	if !ok {
		t.Fatal("expected ok=true")
	}
	if !strings.Contains(gotSubject, "检测失败") || !strings.Contains(gotSubject, "US") {
		t.Fatalf("unexpected failure subject: %q", gotSubject)
	}
	if strings.Contains(gotSubject, "None") {
		t.Fatalf("subject should not contain literal None: %q", gotSubject)
	}
	if !strings.Contains(gotText, "检测失败") || !strings.Contains(gotHTML, "#dd6b20") {
		t.Fatalf("expected orange warning badge and failure description")
	}
}

func TestSendStackAlertRecoveryAfterError(t *testing.T) {
	var gotSubject, gotText, gotHTML string
	n := makeTestNotifier(func(subject, text, html string) bool {
		gotSubject, gotText, gotHTML = subject, text, html
		return true
	})

	ok := n.SendStackAlert(StackAlertParams{
		StackName:   "IPv4",
		OldCountry:  "",
		NewCountry:  "US",
		PublicIP:    "1.2.3.4",
		Source:      "YouTube Premium",
		OldWasError: true,
	})
	if !ok {
		t.Fatal("expected ok=true")
	}
	if !strings.Contains(gotSubject, "恢复") || !strings.Contains(gotSubject, "US") {
		t.Fatalf("unexpected recovery subject: %q", gotSubject)
	}
	if !strings.Contains(gotText, "上次检测失败") || !strings.Contains(gotHTML, "#38a169") {
		t.Fatalf("expected recovery wording and green header")
	}
}

func TestSendStartupNotificationNormal(t *testing.T) {
	var gotSubject, gotText, gotHTML string
	n := makeTestNotifier(func(subject, text, html string) bool {
		gotSubject, gotText, gotHTML = subject, text, html
		return true
	})

	ok := n.SendStartupNotification(StartupNotificationParams{
		DualStatus: DualStatus{
			IPv4: StackSummary{Country: "US", IP: "1.2.3.4", Source: "YouTube Premium"},
			IPv6: StackSummary{Country: "不可达/未配置", IP: "无", Source: "none"},
		},
		CheckV4:     true,
		CheckV6:     true,
		V4Country:   "US",
		V4Available: true,
	})
	if !ok {
		t.Fatal("expected ok=true")
	}
	if !strings.Contains(gotSubject, "启动通知") || !strings.Contains(gotSubject, "IPv4: US") {
		t.Fatalf("unexpected startup subject: %q", gotSubject)
	}
	if !strings.Contains(gotText, "1.2.3.4") || !strings.Contains(gotHTML, "1.2.3.4") {
		t.Fatalf("expected IP in startup notification body")
	}
}

func TestSendStartupNotificationCNAlert(t *testing.T) {
	var gotSubject, gotHTML string
	n := makeTestNotifier(func(subject, _, html string) bool {
		gotSubject, gotHTML = subject, html
		return true
	})

	ok := n.SendStartupNotification(StartupNotificationParams{
		DualStatus: DualStatus{
			IPv4: StackSummary{Country: "CN", IP: "1.2.3.4", Source: "YouTube Premium (CN Lockout)"},
			IPv6: StackSummary{Country: "不可达/未配置", IP: "无", Source: "none"},
		},
		CheckV4:     true,
		CheckV6:     true,
		V4Country:   "CN",
		V4Available: true,
	})
	if !ok {
		t.Fatal("expected ok=true")
	}
	if !strings.Contains(gotSubject, "启动告警") || !strings.Contains(gotSubject, "CN") {
		t.Fatalf("unexpected CN startup subject: %q", gotSubject)
	}
	if !strings.Contains(gotHTML, "#e53e3e") {
		t.Fatalf("expected red alert badge in HTML")
	}
}
