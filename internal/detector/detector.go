package detector

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// IPFamily represents an IP stack family.
type IPFamily string

const (
	FamilyIPv4 IPFamily = "IPv4"
	FamilyIPv6 IPFamily = "IPv6"

	DefaultUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"
)

var (
	reNotAvailable     = regexp.MustCompile(`(?i)Premium is not available in your country`)
	reCountryCode      = regexp.MustCompile(`"countryCode":"([A-Z]{2})"`)
	reInnerTubeGL      = regexp.MustCompile(`"INNERTUBE_CONTEXT_GL":"([A-Z]{2})"`)
	reServiceAvailable = regexp.MustCompile(`(?i)ad-free|ad free|try it free|1-month free`)
	reGL               = regexp.MustCompile(`"GL":"([A-Z]{2})"`)

	rePlainIP = regexp.MustCompile(`(?m)^([0-9a-fA-F:.]+)$`)
	reTraceIP = regexp.MustCompile(`(?m)ip=([0-9a-fA-F:.]+)`)
)

// StackResult holds detection output for a single IP stack.
type StackResult struct {
	Family    IPFamily
	Available bool
	Country   string // empty string represents unknown / detection failure
	PublicIP  string
	Source    string
	Error     string
}

// DualStackResult holds detection results for both IPv4 and IPv6.
type DualStackResult struct {
	IPv4 StackResult
	IPv6 StackResult
}

// Detector defines the detection interface used by CLI orchestration.
type Detector interface {
	DetectStack(family IPFamily, fetchIP bool) StackResult
	VerifyChange(expectedCountry string, family IPFamily, debounce time.Duration) bool
}

// RegionDetector probes public egress IP and Google/YouTube region independently per IP stack.
type RegionDetector struct {
	Proxy       string
	InsecureSSL bool
	Verbose     bool
	SleepFunc   func(time.Duration)
}

// NewRegionDetector creates a RegionDetector with default settings.
func NewRegionDetector(proxy string, insecureSSL, verbose bool) *RegionDetector {
	return &RegionDetector{
		Proxy:       proxy,
		InsecureSSL: insecureSSL,
		Verbose:     verbose,
		SleepFunc:   time.Sleep,
	}
}

func (d *RegionDetector) buildClient(family IPFamily, timeout time.Duration, checkRedirect func(req *http.Request, via []*http.Request) error) *http.Client {
	dialer := &net.Dialer{
		Timeout:   timeout,
		KeepAlive: 15 * time.Second,
	}

	transport := &http.Transport{
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: d.InsecureSSL, //nolint:gosec // user opt-in via --insecure / INSECURE_SSL
		},
		TLSHandshakeTimeout: timeout,
		DisableKeepAlives:   true,
	}

	if d.Proxy != "" {
		if proxyURL, err := url.Parse(d.Proxy); err == nil {
			transport.Proxy = http.ProxyURL(proxyURL)
		}
		transport.DialContext = dialer.DialContext
	} else {
		network := "tcp4"
		if family == FamilyIPv6 {
			network = "tcp6"
		}
		transport.DialContext = func(ctx context.Context, _, addr string) (net.Conn, error) {
			return dialer.DialContext(ctx, network, addr)
		}
	}

	return &http.Client{
		Transport:     transport,
		Timeout:       timeout,
		CheckRedirect: checkRedirect,
	}
}

type ipEndpoint struct {
	url     string
	pattern *regexp.Regexp
}

// GetPublicIP fetches the current egress public IP for the specified IP family.
func (d *RegionDetector) GetPublicIP(family IPFamily, timeout time.Duration) string {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}

	var endpoints []ipEndpoint
	if family == FamilyIPv6 {
		endpoints = []ipEndpoint{
			{url: "https://api6.ipify.org", pattern: rePlainIP},
			{url: "https://v6.ident.me", pattern: rePlainIP},
			{url: "https://ipv6.icanhazip.com", pattern: rePlainIP},
		}
	} else {
		endpoints = []ipEndpoint{
			{url: "https://api4.ipify.org", pattern: rePlainIP},
			{url: "https://cloudflare.com/cdn-cgi/trace", pattern: reTraceIP},
			{url: "https://api.ipify.org", pattern: rePlainIP},
			{url: "https://checkip.amazonaws.com", pattern: rePlainIP},
		}
	}

	client := d.buildClient(family, timeout, nil)
	for _, ep := range endpoints {
		req, err := http.NewRequest(http.MethodGet, ep.url, nil)
		if err != nil {
			continue
		}
		req.Header.Set("User-Agent", DefaultUA)

		resp, err := client.Do(req)
		if err != nil {
			if d.Verbose {
				fmt.Printf("[*] 从 %s 获取 IP 失败: %v\n", ep.url, err)
			}
			continue
		}

		bodyBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		_ = resp.Body.Close()
		if readErr != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
			continue
		}

		body := strings.TrimSpace(string(bodyBytes))
		matches := ep.pattern.FindStringSubmatch(body)
		if len(matches) > 1 {
			ip := strings.TrimSpace(matches[1])
			if d.Verbose {
				fmt.Printf("[*] 获取到公网 IP (%s): %s (来自 %s)\n", family, ip, ep.url)
			}
			return ip
		}
	}

	return ""
}

// ParseYouTubePremiumHTML parses YouTube Premium HTML to detect country and CN lockout.
func ParseYouTubePremiumHTML(html string) (string, string) {
	// 1. Core CN lockout marker: www.google.cn or google.cn
	if strings.Contains(html, "www.google.cn") || strings.Contains(html, "google.cn") {
		return "CN", "YouTube Premium (CN Lockout)"
	}

	// 2. Check if Premium is unavailable in user's country
	isNotAvailable := reNotAvailable.MatchString(html)

	// 3. Explicit country fields (countryCode first, then INNERTUBE_CONTEXT_GL)
	if matches := reCountryCode.FindStringSubmatch(html); len(matches) > 1 {
		return matches[1], "YouTube Premium"
	}

	if matches := reInnerTubeGL.FindStringSubmatch(html); len(matches) > 1 && !isNotAvailable {
		return matches[1], "YouTube Premium"
	}

	// 4. Check for service-available markers
	hasServiceAvailable := reServiceAvailable.MatchString(html)

	// 5. Fallback GL field: only trust when service is available and not marked unavailable
	if matches := reGL.FindStringSubmatch(html); len(matches) > 1 && hasServiceAvailable && !isNotAvailable {
		return matches[1], "YouTube Premium"
	}

	return "", "none"
}

func isGoogleCNURL(rawURL string) bool {
	return strings.Contains(rawURL, "google.com.hk") || strings.Contains(rawURL, "google.cn")
}

// GetGoogleRegion detects the country recognized by Google/YouTube with cross-verification.
func (d *RegionDetector) GetGoogleRegion(family IPFamily, timeout time.Duration) (string, string) {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}

	setHeaders := func(req *http.Request) {
		req.Header.Set("User-Agent", DefaultUA)
		req.Header.Set("Accept-Language", "en-US,en;q=0.9")
		req.Header.Set("Cookie", "CONSENT=YES+cb.20220301-11-p0.en+FX+700; PREF=hl=en&tz=UTC")
	}

	var ytCountry string
	ytSource := "none"

	// 1. Primary: YouTube Premium
	ytClient := d.buildClient(family, timeout, nil)
	if req, err := http.NewRequest(http.MethodGet, "https://www.youtube.com/premium", nil); err == nil {
		setHeaders(req)
		resp, err := ytClient.Do(req)
		if err != nil {
			if d.Verbose {
				fmt.Printf("[!] (%s) 请求 YouTube 异常: %v\n", family, err)
			}
		} else {
			bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
			_ = resp.Body.Close()
			ytCountry, ytSource = ParseYouTubePremiumHTML(string(bodyBytes))
			if ytCountry == "CN" {
				return "CN", ytSource
			}
		}
	}

	// 2. Cross-verification: check whether google.com redirects to google.com.hk / google.cn
	googleIsCN := false
	googleClient := d.buildClient(family, timeout, func(req *http.Request, via []*http.Request) error {
		if isGoogleCNURL(req.URL.String()) {
			googleIsCN = true
		}
		if len(via) >= 10 {
			return http.ErrUseLastResponse
		}
		return nil
	})
	if req, err := http.NewRequest(http.MethodGet, "https://www.google.com", nil); err == nil {
		setHeaders(req)
		resp, err := googleClient.Do(req)
		if err != nil {
			if d.Verbose {
				fmt.Printf("[!] (%s) 请求 Google 异常: %v\n", family, err)
			}
		} else {
			if resp.Request != nil && isGoogleCNURL(resp.Request.URL.String()) {
				googleIsCN = true
			}
			if isGoogleCNURL(resp.Header.Get("Location")) {
				googleIsCN = true
			}
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64*1024))
			_ = resp.Body.Close()
		}
	}

	if googleIsCN {
		return "CN", "Google Redirect (HK/CN)"
	}

	if ytCountry != "" && ytCountry != "CN" {
		return ytCountry, ytSource
	}

	// 3. Fallback: Google Services Sitemap
	sitemapIsCN := false
	sitemapClient := d.buildClient(family, timeout, func(req *http.Request, via []*http.Request) error {
		if isGoogleCNURL(req.URL.String()) {
			sitemapIsCN = true
		}
		if len(via) >= 10 {
			return http.ErrUseLastResponse
		}
		return nil
	})
	if req, err := http.NewRequest(http.MethodGet, "https://www.google.com/services/sitemap.xml", nil); err == nil {
		setHeaders(req)
		resp, err := sitemapClient.Do(req)
		if err == nil {
			if resp.Request != nil && isGoogleCNURL(resp.Request.URL.String()) {
				sitemapIsCN = true
			}
			if isGoogleCNURL(resp.Header.Get("Location")) {
				sitemapIsCN = true
			}
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64*1024))
			_ = resp.Body.Close()
		}
	}
	if sitemapIsCN {
		return "CN", "Google Services (HK/CN)"
	}

	return "", "none"
}

// DetectStack runs public IP and Google region detection for a single IP stack.
func (d *RegionDetector) DetectStack(family IPFamily, fetchIP bool) StackResult {
	var publicIP string
	if fetchIP {
		publicIP = d.GetPublicIP(family, 5*time.Second)
	}
	country, source := d.GetGoogleRegion(family, 10*time.Second)

	return StackResult{
		Family:    family,
		Available: country != "" || publicIP != "",
		Country:   country,
		PublicIP:  publicIP,
		Source:    source,
	}
}

// Detect runs single-stack IPv4 detection.
func (d *RegionDetector) Detect(fetchIP bool) StackResult {
	return d.DetectStack(FamilyIPv4, fetchIP)
}

// DetectDualStack runs independent detection for both IPv4 and IPv6.
func (d *RegionDetector) DetectDualStack(fetchIP bool) DualStackResult {
	return DualStackResult{
		IPv4: d.DetectStack(FamilyIPv4, fetchIP),
		IPv6: d.DetectStack(FamilyIPv6, fetchIP),
	}
}

// VerifyChange waits for debounce and re-checks the Google region to filter flapping.
func (d *RegionDetector) VerifyChange(expectedCountry string, family IPFamily, debounce time.Duration) bool {
	if debounce <= 0 {
		debounce = 3 * time.Second
	}
	if d.Verbose {
		fmt.Printf("[*] 发现 %s 变动，等待 %.0f 秒后进行二次复测防抖...\n", family, debounce.Seconds())
	}
	sleepFn := d.SleepFunc
	if sleepFn == nil {
		sleepFn = time.Sleep
	}
	sleepFn(debounce)
	recheckCountry, _ := d.GetGoogleRegion(family, 10*time.Second)
	return recheckCountry == expectedCountry
}
