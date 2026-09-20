package crawlbase

import (
	"net/http"
	"net/url"
	"strings"
)

// defaultHost is the host of DefaultBaseURL; requests aimed at it are
// rewritten when Config.BaseURL points elsewhere.
const defaultHost = "api.crawlbase.com"

// transport is the single place that decorates outgoing requests: it sets
// User-Agent (crawlbase-go exposes no header hooks) and, when the client
// targets a non-default BaseURL, rewrites scheme/host/path-prefix so the
// SDK's hard-wired endpoint can be pointed at an httptest server.
type transport struct {
	base      http.RoundTripper
	userAgent string
	rewrite   *url.URL // nil when BaseURL is the default
}

// newTransport wraps base (http.DefaultTransport when nil).
func newTransport(base http.RoundTripper, userAgent string, baseURL *url.URL) *transport {
	if base == nil {
		base = http.DefaultTransport
	}
	t := &transport{base: base, userAgent: userAgent}
	if baseURL != nil && !strings.EqualFold(baseURL.Host, defaultHost) {
		t.rewrite = baseURL
	}
	return t
}

// RoundTrip implements http.RoundTripper. The request is cloned before
// modification, as the interface contract requires.
func (t *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	if t.userAgent != "" && r.Header.Get("User-Agent") == "" {
		r.Header.Set("User-Agent", t.userAgent)
	}
	if t.rewrite != nil && strings.EqualFold(r.URL.Host, defaultHost) {
		r.URL.Scheme = t.rewrite.Scheme
		r.URL.Host = t.rewrite.Host
		if prefix := strings.TrimRight(t.rewrite.Path, "/"); prefix != "" {
			r.URL.Path = prefix + r.URL.Path
			if r.URL.RawPath != "" {
				r.URL.RawPath = prefix + r.URL.RawPath
			}
		}
		r.Host = t.rewrite.Host
	}
	return t.base.RoundTrip(r)
}
