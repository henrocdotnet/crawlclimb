package crawlbase

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestNewDefaults(t *testing.T) {
	c, err := New(Config{})
	if err != nil {
		t.Fatal(err)
	}
	if c.cfg.Timeout != DefaultTimeout || c.cfg.Retries != DefaultRetries ||
		c.cfg.BaseURL != DefaultBaseURL || c.cfg.UserAgent != DefaultUserAgent {
		t.Errorf("defaults not applied: %+v", c.cfg)
	}
	if c.http.Timeout != DefaultTimeout {
		t.Errorf("http timeout=%s", c.http.Timeout)
	}
	c, err = New(Config{Retries: -1})
	if err != nil {
		t.Fatal(err)
	}
	if c.cfg.Retries != 0 {
		t.Errorf("negative Retries should disable retries, got %d", c.cfg.Retries)
	}
	if _, err := New(Config{BaseURL: "::bad"}); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("bad BaseURL: got %v", err)
	}
	if _, err := New(Config{BaseURL: "no-scheme"}); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("schemeless BaseURL: got %v", err)
	}
}

func TestNewDoesNotMutateSuppliedHTTPClient(t *testing.T) {
	orig := &http.Client{Timeout: 5 * time.Second}
	c, err := New(Config{HTTPClient: orig, UserAgent: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if orig.Transport != nil {
		t.Error("caller's http.Client was mutated")
	}
	if c.http == orig {
		t.Error("client must copy the supplied http.Client")
	}
	if c.http.Timeout != 5*time.Second {
		t.Errorf("supplied Timeout not preserved: %s", c.http.Timeout)
	}
	if _, ok := c.http.Transport.(*transport); !ok {
		t.Errorf("transport not wrapped: %T", c.http.Transport)
	}
}

func TestCrawlTokenSelection(t *testing.T) {
	cases := []struct {
		name    string
		cfg     Config
		p       CrawlParams
		want    TokenType
		wantErr error
	}{
		{"normal", Config{Token: "n", JSToken: "j"}, CrawlParams{}, TokenNormal, nil},
		{"js by device", Config{Token: "n", JSToken: "j"}, CrawlParams{Device: "mobile"}, TokenJS, nil},
		{"js forced", Config{Token: "n", JSToken: "j"}, CrawlParams{ForceJS: true}, TokenJS, nil},
		{"js missing", Config{Token: "n"}, CrawlParams{Screenshot: true}, "", ErrJSTokenRequired},
		{"normal missing, no fallback to js", Config{JSToken: "j"}, CrawlParams{}, "", ErrNormalTokenRequired},
		{"none", Config{}, CrawlParams{}, "", ErrNormalTokenRequired},
	}
	for _, tc := range cases {
		c, err := New(tc.cfg)
		if err != nil {
			t.Fatal(err)
		}
		got, err := c.crawlToken(tc.p)
		if !errors.Is(err, tc.wantErr) || got != tc.want {
			t.Errorf("%s: got (%q,%v) want (%q,%v)", tc.name, got, err, tc.want, tc.wantErr)
		}
	}
}

func TestCrawlMissingTokenNoRequest(t *testing.T) {
	var hits counter
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.inc() }))
	defer srv.Close()
	c := newTestClient(t, srv, Config{Token: "n"})
	_, err := c.Crawl(context.Background(), CrawlParams{URL: "https://e.com", Device: "mobile"})
	if !errors.Is(err, ErrJSTokenRequired) {
		t.Errorf("got %v", err)
	}
	c = newTestClient(t, srv, Config{JSToken: "j"})
	_, err = c.Crawl(context.Background(), CrawlParams{URL: "https://e.com"})
	if !errors.Is(err, ErrNormalTokenRequired) {
		t.Errorf("got %v", err)
	}
	if _, err := c.Crawl(context.Background(), CrawlParams{}); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("empty url: got %v", err)
	}
	if hits.get() != 0 {
		t.Errorf("no request should be sent, got %d", hits.get())
	}
}

func TestStorageTokenSelection(t *testing.T) {
	cases := []struct {
		name    string
		cfg     Config
		useJS   bool
		want    TokenType
		wantErr error
	}{
		{"normal preferred", Config{Token: "n", JSToken: "j"}, false, TokenNormal, nil},
		{"js requested", Config{Token: "n", JSToken: "j"}, true, TokenJS, nil},
		{"js requested but missing", Config{Token: "n"}, true, "", ErrJSTokenRequired},
		{"fallback to js", Config{JSToken: "j"}, false, TokenJS, nil},
		{"none", Config{}, false, "", ErrNoToken},
		{"none js", Config{}, true, "", ErrJSTokenRequired},
	}
	for _, tc := range cases {
		c, err := New(tc.cfg)
		if err != nil {
			t.Fatal(err)
		}
		got, err := c.storageToken(tc.useJS)
		if !errors.Is(err, tc.wantErr) || got != tc.want {
			t.Errorf("%s: got (%q,%v) want (%q,%v)", tc.name, got, err, tc.want, tc.wantErr)
		}
	}
}

func TestAPIError(t *testing.T) {
	e := &APIError{Op: "crawl", Message: "boom", Status: 200, CBStatus: 520, OriginalStatus: 503, cause: ErrNotFound}
	want := "crawlbase: crawl: boom (status=200, cb_status=520, original_status=503)"
	if e.Error() != want {
		t.Errorf("Error()=%q want %q", e.Error(), want)
	}
	if !errors.Is(e, ErrNotFound) {
		t.Error("errors.Is through APIError failed")
	}
	var target *APIError
	if !errors.As(error(e), &target) {
		t.Error("errors.As failed")
	}
	if (&APIError{Message: "x"}).Error() != "crawlbase: x" {
		t.Errorf("minimal Error()=%q", (&APIError{Message: "x"}).Error())
	}
}

func TestRedact(t *testing.T) {
	if redact("") != "<none>" || redact("abc") != "****" || redact("abcdefgh") != "abcd…" {
		t.Errorf("redact: %q %q %q", redact(""), redact("abc"), redact("abcdefgh"))
	}
}

func TestLogfNilSafeAndRedacts(t *testing.T) {
	c, _ := New(Config{Token: "secrettoken"})
	c.logf("no panic %d", 1)

	var lines []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		crawlOK(w, "ok", "200", "200")
	}))
	defer srv.Close()
	c = newTestClient(t, srv, Config{Token: "secrettoken", Logf: func(f string, a ...any) {
		lines = append(lines, strings.TrimSpace(strings.ReplaceAll(f, "%", "%%")))
		lines = append(lines, strings.TrimSpace(sprintf(f, a...)))
	}})
	if _, err := c.Crawl(context.Background(), CrawlParams{URL: "https://e.com"}); err != nil {
		t.Fatal(err)
	}
	if len(lines) == 0 {
		t.Fatal("expected debug lines")
	}
	for _, l := range lines {
		if strings.Contains(l, "secrettoken") {
			t.Errorf("token leaked in log: %q", l)
		}
	}
}

func TestTransportRewrite(t *testing.T) {
	def, _ := url.Parse(DefaultBaseURL)
	if newTransport(nil, "ua", def).rewrite != nil {
		t.Error("default BaseURL must not rewrite")
	}
	var got *http.Request
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		got = r
		return &http.Response{StatusCode: 200, Body: http.NoBody, Header: http.Header{}}, nil
	})
	base, _ := url.Parse("http://127.0.0.1:9/prefix/")
	tr := newTransport(rt, "ua/1", base)
	req, _ := http.NewRequest(http.MethodGet, "https://api.crawlbase.com/storage/rids?token=x", nil)
	resp, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if got.URL.String() != "http://127.0.0.1:9/prefix/storage/rids?token=x" {
		t.Errorf("rewritten URL=%s", got.URL)
	}
	if got.Host != "127.0.0.1:9" || got.Header.Get("User-Agent") != "ua/1" {
		t.Errorf("host=%q ua=%q", got.Host, got.Header.Get("User-Agent"))
	}
	if req.URL.Host != "api.crawlbase.com" || req.Header.Get("User-Agent") != "" {
		t.Error("original request was mutated")
	}
	// Foreign hosts pass through untouched; explicit UA preserved.
	req, _ = http.NewRequest(http.MethodGet, "https://other.example/x", nil)
	req.Header.Set("User-Agent", "mine")
	_, _ = tr.RoundTrip(req)
	if got.URL.Host != "other.example" || got.Header.Get("User-Agent") != "mine" {
		t.Errorf("foreign host altered: %s ua=%s", got.URL, got.Header.Get("User-Agent"))
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
