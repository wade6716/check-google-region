package detector

import (
	"strings"
	"testing"
)

func TestParseYouTubeCNLockout(t *testing.T) {
	sampleHTML := `<html>` +
		`<script>ytcfg.set({"GL":"US","HL":"zh-CN"});</script>` +
		`<div>Premium is not available in your country</div>` +
		`<a href="https://www.google.cn/intl/zh-CN/policies/terms/">服务条款</a>` +
		`</html>`

	country, source := ParseYouTubePremiumHTML(sampleHTML)
	if country != "CN" {
		t.Fatalf("expected CN, got %q", country)
	}
	if !strings.Contains(source, "CN Lockout") {
		t.Fatalf("expected CN Lockout source, got %q", source)
	}
}

func TestParseYouTubeUnavailableWithGLUS(t *testing.T) {
	sampleHTML := `<html>` +
		`<script>ytcfg.set({"GL":"US"});</script>` +
		`<div>Premium is not available in your country</div>` +
		`</html>`

	country, _ := ParseYouTubePremiumHTML(sampleHTML)
	if country != "" {
		t.Fatalf("expected empty country when unavailable, got %q", country)
	}
}

func TestParseYouTubeNormalCountryCode(t *testing.T) {
	sampleHTML := `<html>` +
		`<div>Ad-free videos, downloads, and background play</div>` +
		`<script>var config = {"countryCode":"HK","GL":"HK"};</script>` +
		`</html>`

	country, source := ParseYouTubePremiumHTML(sampleHTML)
	if country != "HK" || source != "YouTube Premium" {
		t.Fatalf("expected (HK, YouTube Premium), got (%q, %q)", country, source)
	}
}

func TestParseYouTubeNormalInnerTubeGL(t *testing.T) {
	sampleHTML := `<html>` +
		`<div>1-month free trial, ad-free music</div>` +
		`<script>ytcfg.set({"INNERTUBE_CONTEXT_GL":"JP","GL":"JP"});</script>` +
		`</html>`

	country, source := ParseYouTubePremiumHTML(sampleHTML)
	if country != "JP" || source != "YouTube Premium" {
		t.Fatalf("expected (JP, YouTube Premium), got (%q, %q)", country, source)
	}
}

func TestParseYouTubeNormalGL(t *testing.T) {
	sampleHTML := `<html>` +
		`<div>Ad-free and background play</div>` +
		`<script>ytcfg.set({"GL":"US"});</script>` +
		`</html>`

	country, _ := ParseYouTubePremiumHTML(sampleHTML)
	if country != "US" {
		t.Fatalf("expected US, got %q", country)
	}
}
