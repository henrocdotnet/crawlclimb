// Package crawlbase wraps the Crawlbase Crawling API and Cloud Storage API.
//
// Crawling goes through the official crawlbase-go SDK; storage is a thin
// net/http client. Both share one retry policy (see retry.go) and one
// decorated transport (see transport.go).
package crawlbase

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	cb "github.com/crawlbase/crawlbase-go"
)

// Defaults applied by New for zero-valued Config fields.
const (
	DefaultBaseURL   = "https://api.crawlbase.com"
	DefaultTimeout   = 90 * time.Second
	DefaultRetries   = 3
	DefaultUserAgent = "crawlclimb"
)

// Config configures a Client. Both tokens may be empty; token requirements
// are enforced lazily per call so storage works with a single token.
type Config struct {
	Token      string                           // normal token, may be empty
	JSToken    string                           // js token, may be empty
	Timeout    time.Duration                    // default 90s
	Retries    int                              // default 3; negative disables retries
	BaseURL    string                           // default "https://api.crawlbase.com"; tests override
	UserAgent  string                           // "crawlclimb/<version>"
	Logf       func(format string, args ...any) // nil = no debug logging
	HTTPClient *http.Client                     // optional; default new client with Timeout
}

// Client talks to Crawlbase. It is safe for concurrent use.
type Client struct {
	cfg     Config
	baseURL *url.URL
	http    *http.Client

	backoffBase time.Duration // overridable in tests

	mu   sync.Mutex
	apis map[TokenType]*cb.CrawlingAPI
}

// New builds a Client, applying defaults for zero-valued fields. It fails
// only on a malformed BaseURL; missing tokens surface per call as
// ErrNormalTokenRequired / ErrJSTokenRequired / ErrNoToken.
func New(cfg Config) (*Client, error) {
	if cfg.Timeout <= 0 {
		cfg.Timeout = DefaultTimeout
	}
	switch {
	case cfg.Retries < 0:
		cfg.Retries = 0
	case cfg.Retries == 0:
		cfg.Retries = DefaultRetries
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = DefaultBaseURL
	}
	if cfg.UserAgent == "" {
		cfg.UserAgent = DefaultUserAgent
	}
	base, err := url.Parse(cfg.BaseURL)
	if err != nil || base.Scheme == "" || base.Host == "" {
		return nil, fmt.Errorf("%w: invalid BaseURL %q", ErrInvalidParams, cfg.BaseURL)
	}

	// Never mutate the caller's *http.Client: shallow-copy and swap the
	// transport for the decorating one.
	var hc http.Client
	if cfg.HTTPClient != nil {
		hc = *cfg.HTTPClient
	} else {
		hc.Timeout = cfg.Timeout
	}
	hc.Transport = newTransport(hc.Transport, cfg.UserAgent, base)

	return &Client{
		cfg:         cfg,
		baseURL:     base,
		http:        &hc,
		backoffBase: time.Second,
		apis:        map[TokenType]*cb.CrawlingAPI{},
	}, nil
}

// logf writes a debug line via Config.Logf; a no-op when Logf is nil.
func (c *Client) logf(format string, args ...any) {
	if c.cfg.Logf != nil {
		c.cfg.Logf(format, args...)
	}
}

// HasToken reports whether the token of type t is configured.
func (c *Client) HasToken(t TokenType) bool {
	return c.token(t) != ""
}

// token returns the raw token for t ("" when unset).
func (c *Client) token(t TokenType) string {
	if t == TokenJS {
		return c.cfg.JSToken
	}
	return c.cfg.Token
}

// crawlToken picks the token type for p following the reference client:
// JS-only features require the JS token (no fallback); everything else
// uses the normal token (no fallback either).
func (c *Client) crawlToken(p CrawlParams) (TokenType, error) {
	if p.NeedsJSToken() {
		if c.cfg.JSToken == "" {
			return "", ErrJSTokenRequired
		}
		return TokenJS, nil
	}
	if c.cfg.Token == "" {
		return "", ErrNormalTokenRequired
	}
	return TokenNormal, nil
}

// storageToken mirrors pickStorageToken: UseJS → JS token or
// ErrJSTokenRequired; otherwise normal token, else JS token, else ErrNoToken.
func (c *Client) storageToken(useJS bool) (TokenType, error) {
	if useJS {
		if c.cfg.JSToken == "" {
			return "", ErrJSTokenRequired
		}
		return TokenJS, nil
	}
	if c.cfg.Token != "" {
		return TokenNormal, nil
	}
	if c.cfg.JSToken != "" {
		return TokenJS, nil
	}
	return "", ErrNoToken
}

// api returns the lazily constructed CrawlingAPI for token type t.
func (c *Client) api(t TokenType) (*cb.CrawlingAPI, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if a, ok := c.apis[t]; ok {
		return a, nil
	}
	a, err := cb.NewCrawlingAPI(c.token(t))
	if err != nil {
		return nil, fmt.Errorf("crawlbase: init %s api: %w", t, err)
	}
	a.Timeout = c.cfg.Timeout
	a.HTTPClient = c.http
	c.apis[t] = a
	return a, nil
}

// redact shortens a token for logs: first 4 characters plus an ellipsis.
func redact(token string) string {
	if token == "" {
		return "<none>"
	}
	if len(token) <= 4 {
		return "****"
	}
	return token[:4] + "…"
}

// redactErr renders a transport error for messages and logs with token
// occurrences masked. net/http's *url.Error embeds the full request URL,
// query string included, so the raw text would leak the token onto
// stderr and into --json error envelopes.
func redactErr(err error, token string) string {
	msg := err.Error()
	if token == "" {
		return msg
	}
	masked := redact(token)
	msg = strings.ReplaceAll(msg, token, masked)
	if esc := url.QueryEscape(token); esc != token {
		msg = strings.ReplaceAll(msg, esc, masked)
	}
	return msg
}

// crawlAPI is the subset of *cb.CrawlingAPI used by Crawl.
type crawlAPI interface {
	GetWithContext(ctx context.Context, targetURL string, options map[string]string) (*cb.Response, error)
}
