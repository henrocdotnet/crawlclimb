package crawlbase

import (
	"encoding/json"
	"strconv"
)

// TokenType identifies which Crawlbase token a request used. Storage is
// per-token, so callers must remember it to query the right bucket.
type TokenType string

const (
	// TokenNormal is the regular (TCP) token.
	TokenNormal TokenType = "normal"
	// TokenJS is the JavaScript-rendering token.
	TokenJS TokenType = "js"
)

// CrawlParams are the Crawling API parameters. Zero values are omitted
// from the request; pointer fields distinguish "unset" from "false"/"0".
type CrawlParams struct {
	URL                string
	UserAgent          string
	Format             string // "json"|"html"|""
	Device             string // desktop|mobile|tablet
	Country            string
	Session            *int
	SessionStickyProxy *bool
	ProxyPool          string
	CorrelationID      string
	GetCookies         *bool
	CustomHeaders      map[string]string
	AjaxWait           *int // ms
	PageWait           *int // ms
	Screenshot         bool
	ScreenshotSelector string
	Mode               string // fullpage|viewport
	Width, Height      *int
	PDF                bool
	Autoparse          bool
	CSSExtractor       map[string]string
	Scraper            string
	Webhook            string
	GetHeaders         *bool
	Store              bool
	StoredData         string
	Scroll             bool
	ScrollInterval     *int
	ForceJS            bool // force the JS token regardless of NeedsJSToken
	// Extra holds raw passthrough query parameters (CLI --param key=value).
	// Entries are merged into Query() only when no typed field already set
	// the same key, so typed fields always win.
	Extra map[string]string
}

// NeedsJSToken mirrors the reference client: a request needs the
// JavaScript token when it uses device, ajax_wait, page_wait, scroll,
// screenshot or pdf, or when ForceJS is set. Following the reference, a
// wait value of 0 does not count.
func (p CrawlParams) NeedsJSToken() bool {
	return p.ForceJS ||
		p.Device != "" ||
		(p.AjaxWait != nil && *p.AjaxWait != 0) ||
		(p.PageWait != nil && *p.PageWait != 0) ||
		p.Scroll ||
		p.Screenshot ||
		p.PDF
}

// Query encodes the non-zero fields as Crawlbase query parameters:
// snake_case keys, JSON for maps, "true"/"false" for booleans and decimal
// for integers. url and token are excluded; ForceJS is local-only.
func (p CrawlParams) Query() map[string]string {
	q := map[string]string{}
	setStr := func(k, v string) {
		if v != "" {
			q[k] = v
		}
	}
	setBool := func(k string, v bool) {
		if v {
			q[k] = "true"
		}
	}
	setBoolPtr := func(k string, v *bool) {
		if v != nil {
			q[k] = strconv.FormatBool(*v)
		}
	}
	setIntPtr := func(k string, v *int) {
		if v != nil {
			q[k] = strconv.Itoa(*v)
		}
	}
	setMap := func(k string, v map[string]string) {
		if len(v) == 0 {
			return
		}
		if b, err := json.Marshal(v); err == nil {
			q[k] = string(b)
		}
	}

	setStr("user_agent", p.UserAgent)
	setStr("format", p.Format)
	setStr("device", p.Device)
	setStr("country", p.Country)
	setIntPtr("session", p.Session)
	setBoolPtr("session_sticky_proxy", p.SessionStickyProxy)
	setStr("proxy_pool", p.ProxyPool)
	setStr("correlation_id", p.CorrelationID)
	setBoolPtr("get_cookies", p.GetCookies)
	setMap("custom_headers", p.CustomHeaders)
	setIntPtr("ajax_wait", p.AjaxWait)
	setIntPtr("page_wait", p.PageWait)
	setBool("screenshot", p.Screenshot)
	setStr("screenshot_selector", p.ScreenshotSelector)
	setStr("mode", p.Mode)
	setIntPtr("width", p.Width)
	setIntPtr("height", p.Height)
	setBool("pdf", p.PDF)
	setBool("autoparse", p.Autoparse)
	setMap("css_extractor", p.CSSExtractor)
	setStr("scraper", p.Scraper)
	setStr("webhook", p.Webhook)
	setBoolPtr("get_headers", p.GetHeaders)
	setBool("store", p.Store)
	setStr("stored_data", p.StoredData)
	setBool("scroll", p.Scroll)
	setIntPtr("scroll_interval", p.ScrollInterval)
	for k, v := range p.Extra {
		if k == "" || k == "url" || k == "token" {
			continue
		}
		if _, exists := q[k]; !exists {
			q[k] = v
		}
	}
	return q
}
