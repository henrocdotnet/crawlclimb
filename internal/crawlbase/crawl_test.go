package crawlbase

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestCrawlSuccessLiftsHeaders(t *testing.T) {
	var gotReq *http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotReq = r.Clone(context.Background())
		h := w.Header()
		h.Set("pc_status", "200")
		h.Set("original_status", "200")
		h.Set("screenshot_url", "https://shots/1.jpg")
		h.Set("rid", "rid-1")
		h.Set("stored_at", "2026-01-01T00:00:00Z")
		h.Set("storage_url", "https://api.crawlbase.com/storage?rid=rid-1")
		h.Set("url", "https://example.com/final")
		h.Set("Set-Cookie", "a=1; Path=/, b=2=x; HttpOnly")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("<html>hi</html>"))
	}))
	defer srv.Close()

	c := newTestClient(t, srv, Config{Token: "normal-tok", JSToken: "js-tok", UserAgent: "crawlclimb/9"})
	res, err := c.Crawl(context.Background(), CrawlParams{
		URL: "https://example.com", Screenshot: true, Store: true, Country: "DE",
	})
	if err != nil {
		t.Fatalf("Crawl: %v", err)
	}
	q := gotReq.URL.Query()
	if q.Get("token") != "js-tok" || q.Get("url") != "https://example.com" ||
		q.Get("screenshot") != "true" || q.Get("store") != "true" || q.Get("country") != "DE" {
		t.Errorf("query=%v", q)
	}
	if gotReq.URL.Path != "/" {
		t.Errorf("path=%q", gotReq.URL.Path)
	}
	if ua := gotReq.Header.Get("User-Agent"); ua != "crawlclimb/9" {
		t.Errorf("User-Agent=%q", ua)
	}
	want := CrawlResult{
		URL: "https://example.com", FinalURL: "https://example.com/final", Status: 200,
		OriginalStatus: 200, CBStatus: 200, TokenType: TokenJS, Body: "<html>hi</html>",
		ScreenshotURL: "https://shots/1.jpg", RID: "rid-1", StoredAt: "2026-01-01T00:00:00Z",
		StorageURL: "https://api.crawlbase.com/storage?rid=rid-1",
	}
	got := *res
	got.Headers, got.Cookies, got.Duration = nil, nil, 0
	if !reflect.DeepEqual(got, want) {
		t.Errorf("result mismatch\n got: %+v\nwant: %+v", got, want)
	}
	if res.Cookies["a"] != "1" || res.Cookies["b"] != "2=x" || len(res.Cookies) != 2 {
		t.Errorf("cookies=%v", res.Cookies)
	}
	if res.Headers["rid"] != "rid-1" {
		t.Errorf("raw headers missing: %v", res.Headers)
	}
	if res.Duration <= 0 {
		t.Error("duration not set")
	}
}

func TestCrawlCBStatusHeaderPreferred(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("cb_status", "200")
		w.Header().Set("original_status", "404")
		_, _ = w.Write([]byte("nf"))
	}))
	defer srv.Close()
	c := newTestClient(t, srv, Config{Token: "n"})
	res, err := c.Crawl(context.Background(), CrawlParams{URL: "https://e.com"})
	if err != nil {
		t.Fatalf("404 is chargeable, expected success: %v", err)
	}
	if res.CBStatus != 200 || res.OriginalStatus != 404 || res.TokenType != TokenNormal {
		t.Errorf("%+v", res)
	}
}

func TestCrawlNonChargeableNotRetried(t *testing.T) {
	var hits counter
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.inc()
		crawlOK(w, "blocked", "200", "503")
	}))
	defer srv.Close()
	c := newTestClient(t, srv, Config{Token: "n"})
	_, err := c.Crawl(context.Background(), CrawlParams{URL: "https://e.com"})
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("want *APIError, got %v", err)
	}
	if apiErr.Op != "crawl" || apiErr.Status != 200 || apiErr.CBStatus != 200 || apiErr.OriginalStatus != 503 || apiErr.Retryable {
		t.Errorf("%+v", apiErr)
	}
	if hits.get() != 1 {
		t.Errorf("hits=%d want 1", hits.get())
	}
}

func TestCrawlMissingCBStatusIsFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("no verdict"))
	}))
	defer srv.Close()
	c := newTestClient(t, srv, Config{Token: "n", Retries: -1})
	_, err := c.Crawl(context.Background(), CrawlParams{URL: "https://e.com"})
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.CBStatus != 0 || apiErr.Retryable {
		t.Errorf("got %v", err)
	}
}

func TestCrawlRetryOn500And429ThenSuccess(t *testing.T) {
	var hits counter
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch hits.inc() {
		case 1:
			http.Error(w, "upstream", http.StatusInternalServerError)
		case 2:
			http.Error(w, "slow down", http.StatusTooManyRequests)
		default:
			crawlOK(w, "ok", "200", "200")
		}
	}))
	defer srv.Close()
	c := newTestClient(t, srv, Config{Token: "n", Retries: 3})
	res, err := c.Crawl(context.Background(), CrawlParams{URL: "https://e.com"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Body != "ok" || hits.get() != 3 {
		t.Errorf("body=%q hits=%d", res.Body, hits.get())
	}
}

func TestCrawlNoRetryOn400(t *testing.T) {
	var hits counter
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.inc()
		http.Error(w, "bad token", http.StatusUnauthorized)
	}))
	defer srv.Close()
	c := newTestClient(t, srv, Config{Token: "n", Retries: 3})
	_, err := c.Crawl(context.Background(), CrawlParams{URL: "https://e.com"})
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != 401 || apiErr.Message != "bad token" || apiErr.Retryable {
		t.Errorf("got %v", err)
	}
	if hits.get() != 1 {
		t.Errorf("hits=%d want 1", hits.get())
	}
}

func TestCrawlCB520Retried(t *testing.T) {
	var hits counter
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.inc() == 1 {
			crawlOK(w, "", "520", "0")
			return
		}
		crawlOK(w, "ok", "200", "200")
	}))
	defer srv.Close()
	c := newTestClient(t, srv, Config{Token: "n"})
	res, err := c.Crawl(context.Background(), CrawlParams{URL: "https://e.com"})
	if err != nil {
		t.Fatal(err)
	}
	if hits.get() != 2 || res.Body != "ok" {
		t.Errorf("hits=%d body=%q", hits.get(), res.Body)
	}
}

func TestCrawlCBOtherNotRetried(t *testing.T) {
	var hits counter
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.inc()
		crawlOK(w, "", "400", "0")
	}))
	defer srv.Close()
	c := newTestClient(t, srv, Config{Token: "n"})
	_, err := c.Crawl(context.Background(), CrawlParams{URL: "https://e.com"})
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.CBStatus != 400 || apiErr.Retryable {
		t.Errorf("got %v", err)
	}
	if hits.get() != 1 {
		t.Errorf("hits=%d want 1", hits.get())
	}
}

func TestCrawlRetriesExhausted(t *testing.T) {
	var hits counter
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.inc()
		http.Error(w, "", http.StatusBadGateway)
	}))
	defer srv.Close()
	c := newTestClient(t, srv, Config{Token: "n", Retries: 2})
	_, err := c.Crawl(context.Background(), CrawlParams{URL: "https://e.com"})
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != 502 || !apiErr.Retryable || apiErr.Message != "Request failed" {
		t.Errorf("got %v", err)
	}
	if hits.get() != 3 {
		t.Errorf("hits=%d want 3 (Retries+1)", hits.get())
	}
}

func TestCrawlTransportErrorRetried(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	srv.Close() // connection refused
	c := newTestClient(t, srv, Config{Token: "n", Retries: 1})
	_, err := c.Crawl(context.Background(), CrawlParams{URL: "https://e.com"})
	var apiErr *APIError
	if !errors.As(err, &apiErr) || !apiErr.Retryable || apiErr.Status != 0 {
		t.Errorf("got %v", err)
	}
}

func TestCrawlContextCancelledDuringBackoff(t *testing.T) {
	var hits counter
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.inc()
		http.Error(w, "", http.StatusInternalServerError)
	}))
	defer srv.Close()
	c := newTestClient(t, srv, Config{Token: "n", Retries: 5})
	c.backoffBase = time.Hour
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(20 * time.Millisecond); cancel() }()
	start := time.Now()
	_, err := c.Crawl(ctx, CrawlParams{URL: "https://e.com"})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("want context.Canceled, got %v", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Error("cancellation not honoured during backoff")
	}
	if hits.get() != 1 {
		t.Errorf("hits=%d want 1", hits.get())
	}
}

func TestCrawlContextCancelledDuringRequest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer srv.Close()
	c := newTestClient(t, srv, Config{Token: "n", Retries: 5})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	_, err := c.Crawl(ctx, CrawlParams{URL: "https://e.com"})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("want DeadlineExceeded, got %v", err)
	}
}

func TestCrawlAlreadyCancelled(t *testing.T) {
	var hits counter
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.inc() }))
	defer srv.Close()
	c := newTestClient(t, srv, Config{Token: "n"})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Crawl(ctx, CrawlParams{URL: "https://e.com"}); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
	if hits.get() != 0 {
		t.Error("request sent despite cancelled ctx")
	}
}

func TestCrawlAPIInstancesCachedPerToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		crawlOK(w, r.URL.Query().Get("token"), "200", "200")
	}))
	defer srv.Close()
	c := newTestClient(t, srv, Config{Token: "n", JSToken: "j"})
	for i := 0; i < 2; i++ {
		r1, err := c.Crawl(context.Background(), CrawlParams{URL: "https://e.com"})
		if err != nil || r1.Body != "n" {
			t.Fatalf("normal: %v %+v", err, r1)
		}
		r2, err := c.Crawl(context.Background(), CrawlParams{URL: "https://e.com", ForceJS: true})
		if err != nil || r2.Body != "j" {
			t.Fatalf("js: %v %+v", err, r2)
		}
	}
	if len(c.apis) != 2 {
		t.Errorf("apis=%d want 2", len(c.apis))
	}
}

func TestParseCookies(t *testing.T) {
	if got := parseCookies("; ;"); got != nil {
		t.Errorf("want nil, got %v", got)
	}
	got := parseCookies("s=abc; Expires=Wed, 21 Oct 2026 07:28:00 GMT; Path=/, t=1")
	if got["s"] != "abc" || got["t"] != "1" || len(got) != 2 {
		t.Errorf("got %v", got)
	}
}

func TestRIDFromURL(t *testing.T) {
	cases := map[string]string{
		"": "",
		"https://api.crawlbase.com/storage?token=abc&rid=1eb71e43": "1eb71e43",
		"https://api.crawlbase.com/storage?token=abc":              "",
		"://bad": "",
	}
	for in, want := range cases {
		if got := ridFromURL(in); got != want {
			t.Errorf("ridFromURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCrawlClientTimeoutRetriedAndRedacted(t *testing.T) {
	var hits counter
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.inc()
		<-r.Context().Done() // never answer; the client's own Timeout must fire
	}))
	defer srv.Close()
	const token = "secrettoken123"
	c := newTestClient(t, srv, Config{Token: token, Retries: 1, Timeout: 50 * time.Millisecond})
	_, err := c.Crawl(context.Background(), CrawlParams{URL: "https://e.com"})
	var apiErr *APIError
	if !errors.As(err, &apiErr) || !apiErr.Retryable {
		t.Fatalf("want retryable APIError, got %v", err)
	}
	if hits.get() != 2 {
		t.Errorf("per-request timeout not retried: hits=%d want 2", hits.get())
	}
	if strings.Contains(err.Error(), token) || strings.Contains(apiErr.Message, token) {
		t.Errorf("token leaked into error text: %v", err)
	}
}

func TestCrawlTransportErrorRedactsToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	srv.Close()
	const token = "secrettoken123"
	c := newTestClient(t, srv, Config{Token: token, Retries: 0})
	_, err := c.Crawl(context.Background(), CrawlParams{URL: "https://e.com"})
	if err == nil || strings.Contains(err.Error(), token) {
		t.Errorf("token leaked into error text: %v", err)
	}
}

// TestScreenshotURLTokenRewrite covers the live-API quirk where the
// screenshot_url header carries the normal token although the image lives
// in the JavaScript token's storage bucket.
func TestScreenshotURLTokenRewrite(t *testing.T) {
	c, err := New(Config{Token: "normal-tok", JSToken: "js-tok", BaseURL: "https://stub.example:8080"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	cases := []struct {
		name string
		raw  string
		tt   TokenType
		want string
	}{
		{"js crawl rewrites the api host", "https://api.crawlbase.com/storage?rid=r1&token=normal-tok", TokenJS,
			"https://api.crawlbase.com/storage?rid=r1&token=js-tok"},
		{"js crawl rewrites the configured base host", "https://stub.example:8080/shot?rid=r1&token=normal-tok", TokenJS,
			"https://stub.example:8080/shot?rid=r1&token=js-tok"},
		{"foreign host is left alone", "https://cdn.example.com/shot.jpg?token=normal-tok", TokenJS,
			"https://cdn.example.com/shot.jpg?token=normal-tok"},
		{"no token parameter is left alone", "https://api.crawlbase.com/shot.jpg?rid=r1", TokenJS,
			"https://api.crawlbase.com/shot.jpg?rid=r1"},
		{"already the right token", "https://api.crawlbase.com/storage?rid=r1&token=js-tok", TokenJS,
			"https://api.crawlbase.com/storage?rid=r1&token=js-tok"},
		{"empty stays empty", "", TokenJS, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := c.screenshotURL(tc.raw, tc.tt); got != tc.want {
				t.Errorf("screenshotURL(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestCrawlLiftsScreenshotRID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("pc_status", "200")
		w.Header().Set("original_status", "200")
		w.Header().Set("screenshot_url", "https://api.crawlbase.com/storage?token=js-token&rid=abc123")
		_, _ = w.Write([]byte("<html></html>"))
	}))
	defer srv.Close()
	c, err := New(Config{Token: "normal-token", JSToken: "js-token", BaseURL: srv.URL, Retries: -1})
	if err != nil {
		t.Fatal(err)
	}
	res, err := c.Crawl(context.Background(), CrawlParams{URL: "https://example.com", Screenshot: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.ScreenshotRID != "abc123" {
		t.Fatalf("ScreenshotRID = %q, want abc123", res.ScreenshotRID)
	}
}
