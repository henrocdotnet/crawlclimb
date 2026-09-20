package crawlbase

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	cb "github.com/crawlbase/crawlbase-go"
)

// chargeableStatuses are the target statuses Crawlbase bills for; any
// other non-zero original_status is a non-chargeable failure.
var chargeableStatuses = map[int]bool{
	0: true, 200: true, 201: true, 204: true, 301: true, 302: true, 404: true, 410: true,
}

// CrawlResult is a successful Crawling API response.
type CrawlResult struct {
	URL            string            `json:"url"`
	FinalURL       string            `json:"final_url,omitempty"` // from `url` header if present
	Status         int               `json:"status"`              // HTTP status from Crawlbase
	OriginalStatus int               `json:"original_status"`
	CBStatus       int               `json:"cb_status"` // pc_status/cb_status header
	TokenType      TokenType         `json:"token_type"`
	Body           string            `json:"body,omitempty"`
	Headers        map[string]string `json:"-"`
	ScreenshotURL  string            `json:"screenshot_url,omitempty"`
	// ScreenshotRID is the storage RID embedded in ScreenshotURL. The image
	// is kept in the JS token's storage bucket; delete it with
	// StorageDelete(rid, useJS=true) when it is no longer needed.
	ScreenshotRID string            `json:"screenshot_rid,omitempty"`
	RID           string            `json:"rid,omitempty"`
	StoredAt      string            `json:"stored_at,omitempty"`
	StorageURL    string            `json:"storage_url,omitempty"`
	Cookies       map[string]string `json:"cookies,omitempty"`
	Duration      time.Duration     `json:"-"`
}

// Crawl performs a GET through the Crawling API with retry. Success
// requires HTTP < 400, cb_status == 200 and a chargeable original_status
// ({0,200,201,204,301,302,404,410}); anything else yields an *APIError.
// Missing-token conditions return ErrJSTokenRequired / ErrNormalTokenRequired.
func (c *Client) Crawl(ctx context.Context, p CrawlParams) (*CrawlResult, error) {
	if p.URL == "" {
		return nil, fmt.Errorf("%w: url is required", ErrInvalidParams)
	}
	tt, err := c.crawlToken(p)
	if err != nil {
		return nil, err
	}
	api, err := c.api(tt)
	if err != nil {
		return nil, err
	}
	opts := p.Query()
	c.logf("crawl: url=%s token=%s(%s) params=%v", p.URL, tt, redact(c.token(tt)), opts)

	start := time.Now()
	res, err := withRetry(ctx, c, "crawl", func(ctx context.Context) (*CrawlResult, error) {
		return c.crawlOnce(ctx, api, tt, p, opts)
	})
	if err != nil {
		return nil, err
	}
	res.Duration = time.Since(start)
	c.logf("crawl: done url=%s status=%d cb_status=%d original_status=%d bytes=%d in %s",
		p.URL, res.Status, res.CBStatus, res.OriginalStatus, len(res.Body), res.Duration)
	return res, nil
}

// crawlOnce performs a single attempt and classifies the outcome.
func (c *Client) crawlOnce(ctx context.Context, api crawlAPI, tt TokenType, p CrawlParams, opts map[string]string) (*CrawlResult, error) {
	// crawlbase-go deletes post_content_type from the options map; copy so
	// retries always send the same parameters.
	options := make(map[string]string, len(opts))
	for k, v := range opts {
		options[k] = v
	}
	res, err := api.GetWithContext(ctx, p.URL, options)
	if err != nil {
		// Only the caller's context ends the retry loop. A per-request
		// http.Client timeout also satisfies errors.Is(err,
		// context.DeadlineExceeded), so testing the error alone would
		// misfile it as a cancellation and skip the retry the reference
		// client performs on TimeoutError.
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &APIError{Op: "crawl", Message: redactErr(err, c.token(tt)), Retryable: true, cause: err}
	}

	cbStatus := cbStatusOf(res)
	if res.StatusCode >= 400 {
		msg := strings.TrimSpace(res.Body)
		if msg == "" {
			msg = "Request failed"
		}
		return nil, &APIError{
			Op:             "crawl",
			Message:        msg,
			Status:         res.StatusCode,
			CBStatus:       cbStatus,
			OriginalStatus: res.OriginalStatus,
			Retryable:      retryableHTTP(res.StatusCode),
		}
	}

	if cbStatus != 200 || !chargeableStatuses[res.OriginalStatus] {
		return nil, &APIError{
			Op:             "crawl",
			Message:        fmt.Sprintf("Non-chargeable response: cb_status=%d, original_status=%d", cbStatus, res.OriginalStatus),
			Status:         res.StatusCode,
			CBStatus:       cbStatus,
			OriginalStatus: res.OriginalStatus,
			Retryable:      retryableCBStatuses[cbStatus],
		}
	}

	h := res.Headers
	out := &CrawlResult{
		URL:            p.URL,
		FinalURL:       h["url"],
		Status:         res.StatusCode,
		OriginalStatus: res.OriginalStatus,
		CBStatus:       cbStatus,
		TokenType:      tt,
		Body:           res.Body,
		Headers:        h,
		ScreenshotURL:  c.screenshotURL(h["screenshot_url"], tt),
		RID:            h["rid"],
		StoredAt:       h["stored_at"],
		StorageURL:     h["storage_url"],
	}
	out.ScreenshotRID = ridFromURL(out.ScreenshotURL)
	if out.RID == "" {
		// Crawlbase does not always send a bare `rid` header on store=true
		// responses; the RID is then only present as a query parameter of
		// storage_url. Recover it so callers can address the item directly.
		out.RID = ridFromURL(out.StorageURL)
	}
	if p.Screenshot && out.ScreenshotURL == "" {
		c.logf("crawl: WARNING screenshot requested but no screenshot_url header; headers=%v", h)
	}
	if sc := h["set-cookie"]; sc != "" {
		out.Cookies = parseCookies(sc)
	}
	return out, nil
}

// screenshotURL repoints a Crawlbase-hosted screenshot URL at the token
// that performed the crawl. Crawlbase builds the screenshot_url header
// with the account's normal token even when the JavaScript token made the
// request, while the image is stored in the JavaScript token's storage
// bucket, so the URL as delivered answers 404 whenever the two tokens
// differ. Only URLs on the API host this client talks to are rewritten,
// so a token can never be handed to a third-party host.
func (c *Client) screenshotURL(raw string, tt TokenType) string {
	if raw == "" {
		return raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	if !strings.EqualFold(u.Host, defaultHost) && !strings.EqualFold(u.Host, c.baseURL.Host) {
		return raw
	}
	q := u.Query()
	token := c.token(tt)
	if q.Get("token") == "" || token == "" || q.Get("token") == token {
		return raw
	}
	q.Set("token", token)
	u.RawQuery = q.Encode()
	c.logf("crawl: screenshot_url re-pointed at the %s token", tt)
	return u.String()
}

// ridFromURL extracts the `rid` query parameter from a storage URL, or "".
func ridFromURL(raw string) string {
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Query().Get("rid")
}

// cbStatusOf returns the Crawlbase verdict, preferring the cb_status header
// over legacy pc_status and finally the SDK's parsed field (which also
// honours JSON envelopes). Independent of the SDK field name across versions.
func cbStatusOf(res *cb.Response) int {
	for _, k := range []string{"cb_status", "pc_status"} {
		if v := res.Headers[k]; v != "" {
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
				return n
			}
		}
	}
	return res.PCStatus
}

// parseCookies mirrors the reference client's Set-Cookie flattening:
// split on ", ", take the name=value pair before the first ";".
func parseCookies(header string) map[string]string {
	cookies := map[string]string{}
	for _, cookie := range strings.Split(header, ", ") {
		nameValue, _, _ := strings.Cut(cookie, ";")
		name, value, ok := strings.Cut(nameValue, "=")
		name, value = strings.TrimSpace(name), strings.TrimSpace(value)
		if ok && name != "" && value != "" {
			cookies[name] = value
		}
	}
	if len(cookies) == 0 {
		return nil
	}
	return cookies
}
