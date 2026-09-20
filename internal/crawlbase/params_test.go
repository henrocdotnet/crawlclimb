package crawlbase

import (
	"reflect"
	"testing"
)

func ptr[T any](v T) *T { return &v }

func TestCrawlParamsQueryEncodesAllFields(t *testing.T) {
	p := CrawlParams{
		URL:                "https://example.com",
		UserAgent:          "UA/1",
		Format:             "json",
		Device:             "mobile",
		Country:            "US",
		Session:            ptr(42),
		SessionStickyProxy: ptr(false),
		ProxyPool:          "residential",
		CorrelationID:      "corr",
		GetCookies:         ptr(true),
		CustomHeaders:      map[string]string{"X-A": "1"},
		AjaxWait:           ptr(1500),
		PageWait:           ptr(0),
		Screenshot:         true,
		ScreenshotSelector: "#main",
		Mode:               "viewport",
		Width:              ptr(1280),
		Height:             ptr(720),
		PDF:                true,
		Autoparse:          true,
		CSSExtractor:       map[string]string{"title": "h1"},
		Scraper:            "amazon-product-details",
		Webhook:            "https://hook",
		GetHeaders:         ptr(false),
		Store:              true,
		StoredData:         "sd",
		Scroll:             true,
		ScrollInterval:     ptr(20),
		ForceJS:            true,
	}
	want := map[string]string{
		"user_agent":           "UA/1",
		"format":               "json",
		"device":               "mobile",
		"country":              "US",
		"session":              "42",
		"session_sticky_proxy": "false",
		"proxy_pool":           "residential",
		"correlation_id":       "corr",
		"get_cookies":          "true",
		"custom_headers":       `{"X-A":"1"}`,
		"ajax_wait":            "1500",
		"page_wait":            "0",
		"screenshot":           "true",
		"screenshot_selector":  "#main",
		"mode":                 "viewport",
		"width":                "1280",
		"height":               "720",
		"pdf":                  "true",
		"autoparse":            "true",
		"css_extractor":        `{"title":"h1"}`,
		"scraper":              "amazon-product-details",
		"webhook":              "https://hook",
		"get_headers":          "false",
		"store":                "true",
		"stored_data":          "sd",
		"scroll":               "true",
		"scroll_interval":      "20",
	}
	if got := p.Query(); !reflect.DeepEqual(got, want) {
		t.Errorf("Query() mismatch\n got: %v\nwant: %v", got, want)
	}
}

func TestCrawlParamsQueryOmitsZeroValues(t *testing.T) {
	got := CrawlParams{URL: "https://example.com"}.Query()
	if len(got) != 0 {
		t.Errorf("expected empty query, got %v", got)
	}
	if _, ok := got["url"]; ok {
		t.Error("url must not be in Query()")
	}
	got = CrawlParams{CustomHeaders: map[string]string{}, CSSExtractor: nil}.Query()
	if len(got) != 0 {
		t.Errorf("empty maps must be omitted, got %v", got)
	}
}

func TestNeedsJSToken(t *testing.T) {
	cases := []struct {
		name string
		p    CrawlParams
		want bool
	}{
		{"plain", CrawlParams{}, false},
		{"country only", CrawlParams{Country: "US"}, false},
		{"device", CrawlParams{Device: "desktop"}, true},
		{"ajax_wait", CrawlParams{AjaxWait: ptr(100)}, true},
		{"ajax_wait zero", CrawlParams{AjaxWait: ptr(0)}, false},
		{"page_wait", CrawlParams{PageWait: ptr(1000)}, true},
		{"scroll", CrawlParams{Scroll: true}, true},
		{"screenshot", CrawlParams{Screenshot: true}, true},
		{"pdf", CrawlParams{PDF: true}, true},
		{"force", CrawlParams{ForceJS: true}, true},
		{"store only", CrawlParams{Store: true}, false},
	}
	for _, tc := range cases {
		if got := tc.p.NeedsJSToken(); got != tc.want {
			t.Errorf("%s: NeedsJSToken()=%v want %v", tc.name, got, tc.want)
		}
	}
}

func TestCrawlParamsQueryMergesExtra(t *testing.T) {
	p := CrawlParams{
		URL:     "https://example.com",
		Country: "US",
		Extra: map[string]string{
			"country":     "DE",  // typed field wins
			"proxy_pool":  "res", // new key passes through
			"url":         "x",   // reserved keys are dropped
			"token":       "y",
			"":            "z",
			"custom_flag": "1",
		},
	}
	got := p.Query()
	want := map[string]string{
		"country":     "US",
		"proxy_pool":  "res",
		"custom_flag": "1",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Query() with Extra mismatch\n got: %v\nwant: %v", got, want)
	}
}
