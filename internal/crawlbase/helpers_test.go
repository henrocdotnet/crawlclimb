package crawlbase

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// newTestClient builds a Client pointed at srv with near-zero backoff.
func newTestClient(t *testing.T, srv *httptest.Server, cfg Config) *Client {
	t.Helper()
	cfg.BaseURL = srv.URL
	if cfg.UserAgent == "" {
		cfg.UserAgent = "crawlclimb/test"
	}
	c, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	c.backoffBase = time.Millisecond
	return c
}

// counter counts requests handled by a test server.
type counter struct{ n atomic.Int32 }

func (c *counter) inc() int { return int(c.n.Add(1)) }
func (c *counter) get() int { return int(c.n.Load()) }

// crawlOK writes a successful crawl response with the given verdict headers.
func crawlOK(w http.ResponseWriter, body string, cbStatus, originalStatus string) {
	w.Header().Set("pc_status", cbStatus)
	w.Header().Set("original_status", originalStatus)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(body))
}

func gzB64(t *testing.T, s string) string {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write([]byte(s)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func sprintf(format string, a ...any) string { return fmt.Sprintf(format, a...) }
