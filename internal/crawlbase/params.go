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
	q := query{}
	q.str("user_agent", p.UserAgent)
	q.str("format", p.Format)
	q.str("device", p.Device)
	q.str("country", p.Country)
	q.intPtr("session", p.Session)
	q.boolPtr("session_sticky_proxy", p.SessionStickyProxy)
	q.str("proxy_pool", p.ProxyPool)
	q.str("correlation_id", p.CorrelationID)
	q.boolPtr("get_cookies", p.GetCookies)
	q.jsonMap("custom_headers", p.CustomHeaders)
	q.intPtr("ajax_wait", p.AjaxWait)
	q.intPtr("page_wait", p.PageWait)
	q.flag("screenshot", p.Screenshot)
	q.str("screenshot_selector", p.ScreenshotSelector)
	q.str("mode", p.Mode)
	q.intPtr("width", p.Width)
	q.intPtr("height", p.Height)
	q.flag("pdf", p.PDF)
	q.flag("autoparse", p.Autoparse)
	q.jsonMap("css_extractor", p.CSSExtractor)
	q.str("scraper", p.Scraper)
	q.str("webhook", p.Webhook)
	q.boolPtr("get_headers", p.GetHeaders)
	q.flag("store", p.Store)
	q.str("stored_data", p.StoredData)
	q.flag("scroll", p.Scroll)
	q.intPtr("scroll_interval", p.ScrollInterval)
	q.extra(p.Extra)
	return q
}

// query accumulates Crawlbase parameters, skipping zero values.
type query map[string]string

func (q query) str(k, v string) {
	if v != "" {
		q[k] = v
	}
}

// flag sets k=true for a set boolean; false is the API default and omitted.
func (q query) flag(k string, v bool) {
	if v {
		q[k] = "true"
	}
}

// boolPtr sends an explicitly set boolean, false included.
func (q query) boolPtr(k string, v *bool) {
	if v != nil {
		q[k] = strconv.FormatBool(*v)
	}
}

func (q query) intPtr(k string, v *int) {
	if v != nil {
		q[k] = strconv.Itoa(*v)
	}
}

func (q query) jsonMap(k string, v map[string]string) {
	if len(v) == 0 {
		return
	}
	if b, err := json.Marshal(v); err == nil {
		q[k] = string(b)
	}
}

// extra adds pass-through parameters without overriding typed fields or
// the reserved url and token keys.
func (q query) extra(m map[string]string) {
	for k, v := range m {
		if k == "" || k == "url" || k == "token" {
			continue
		}
		if _, exists := q[k]; !exists {
			q[k] = v
		}
	}
}
