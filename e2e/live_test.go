//go:build live

package e2e

import (
	"bytes"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

// liveEnv returns the real credentials, or skips when none are present.
// Only the tokens are forwarded: CRAWLBASE_BASE_URL stays unset so the
// binary talks to the real API.
func liveEnv(t *testing.T) map[string]string {
	t.Helper()
	token := os.Getenv("CRAWLBASE_TOKEN")
	if token == "" {
		t.Skip("CRAWLBASE_TOKEN not set; skipping live suite")
	}
	env := map[string]string{"CRAWLBASE_TOKEN": token}
	if js := os.Getenv("CRAWLBASE_JS_TOKEN"); js != "" {
		env["CRAWLBASE_JS_TOKEN"] = js
	}
	return env
}

// TestLiveRoundTrip spends credits: one markdown crawl, one stored crawl,
// one storage read and one delete. It deletes only the RID it created —
// never a listed RID, and never in bulk.
func TestLiveRoundTrip(t *testing.T) {
	env := liveEnv(t)

	stdout, stderr, code := run(t, env, "", "markdown", "https://example.com")
	if code != 0 {
		t.Fatalf("markdown: exit = %d, stderr = %q", code, stderr)
	}
	if !strings.Contains(stdout, "# Example Domain") {
		t.Errorf("markdown stdout = %q", stdout)
	}

	stdout, stderr, code = run(t, env, "", "--json", "crawl", "--store", "https://example.com")
	if code != 0 {
		t.Fatalf("crawl --store: exit = %d, stderr = %q", code, stderr)
	}
	rid, _ := jsonLine(t, stdout)["rid"].(string)
	if rid == "" {
		t.Fatalf("no rid in %q", stdout)
	}
	// Best-effort removal: a failure mid-test must not leave the item
	// behind. Deleting an already-deleted RID simply exits 1.
	t.Cleanup(func() {
		_, _, _ = run(t, env, "", "storage", "delete", rid)
	})

	// Cloud Storage is eventually consistent: a page stored moments ago can
	// still answer 404 (see docs/improvements.md). Poll rather than flake.
	stdout = waitForExit(t, env, 0, "storage", "get", "--rid", rid, "--as", "html")
	if !strings.Contains(stdout, "Example Domain") {
		t.Errorf("stored body = %q", stdout)
	}

	if _, stderr, code = run(t, env, "", "storage", "delete", rid); code != 0 {
		t.Fatalf("storage delete: exit = %d, stderr = %q", code, stderr)
	}

	if out := waitForExit(t, env, 1, "storage", "get", "--rid", rid); out != "" {
		t.Errorf("stdout after delete = %q, want empty", out)
	}
}

// waitForExit runs args until the binary exits with want, for up to 30s.
// Storage reads cost no credits, so polling is free; only the first call
// would have been made anyway.
func waitForExit(t *testing.T, env map[string]string, want int, args ...string) string {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		stdout, stderr, code := run(t, env, "", args...)
		if code == want {
			return stdout
		}
		if time.Now().After(deadline) {
			t.Fatalf("%v: exit = %d after 30s, want %d (stderr %q)", args, code, want, stderr)
		}
		time.Sleep(2 * time.Second)
	}
}

// TestLiveScreenshot spends one JS-token credit and stores nothing. It
// uses --url-only and fetches the image itself because the stored
// screenshot is only eventually readable: the same URL answers 404 for a
// few seconds after the crawl and 200 later (see docs/improvements.md,
// "screenshot download races Crawlbase storage"). The CLI's own download
// and resize path is covered by the stub suite instead.
func TestLiveScreenshot(t *testing.T) {
	env := liveEnv(t)
	js := env["CRAWLBASE_JS_TOKEN"]
	if js == "" {
		t.Skip("CRAWLBASE_JS_TOKEN not set; skipping live screenshot")
	}

	m := jsonLine(t, mustRun(t, env, "", "screenshot", "--json", "screenshot", "--url-only", "https://example.com"))
	shotURL, _ := m["screenshot_url"].(string)
	if shotURL == "" {
		t.Fatalf("no screenshot_url in %v", m)
	}
	// Crawlbase stamps the normal token into this header; the client must
	// re-point it at the token that crawled, or the fetch 404s forever.
	u, err := url.Parse(shotURL)
	if err != nil {
		t.Fatalf("parse screenshot_url: %v", err)
	}
	if tok := u.Query().Get("token"); tok != "" && tok != js {
		t.Errorf("screenshot_url carries the wrong token")
	}

	body := waitForImage(t, shotURL, 30*time.Second)
	cfg, format, err := image.DecodeConfig(bytes.NewReader(body))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if cfg.Width == 0 || cfg.Height == 0 {
		t.Errorf("%s image is %dx%d", format, cfg.Width, cfg.Height)
	}
	t.Logf("screenshot: %s %dx%d, %d bytes", format, cfg.Width, cfg.Height, len(body))
}

// waitForImage polls shotURL until it answers 200, tolerating the 404s
// Crawlbase serves while the screenshot is still being stored.
func waitForImage(t *testing.T, shotURL string, timeout time.Duration) []byte {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		data, status, err := fetch(shotURL)
		switch {
		case err != nil:
			t.Fatalf("fetch screenshot: %v", err)
		case status == http.StatusOK:
			return data
		case status != http.StatusNotFound:
			t.Fatalf("fetch screenshot: HTTP %d", status)
		case time.Now().After(deadline):
			t.Fatalf("screenshot still HTTP 404 after %s", timeout)
		}
		time.Sleep(2 * time.Second)
	}
}

// fetch GETs raw bytes and the status code.
func fetch(raw string) ([]byte, int, error) {
	resp, err := http.Get(raw) //nolint:gosec,noctx // test-only fetch of a URL the API just handed us
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	return data, resp.StatusCode, err
}
