package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henryrivera/crawlclimb/internal/crawlbase"
)

func TestCrawlText(t *testing.T) {
	h := newHarness(t)
	code := h.run("crawl", "https://example.com")
	if code != ExitOK {
		t.Fatalf("exit %d, stderr: %s", code, h.stderr.String())
	}
	out := h.stdout.String()
	if !strings.HasPrefix(out, "<html>") || !strings.HasSuffix(out, "</html>\n") {
		t.Errorf("stdout should be the body only, got %q", out)
	}
	if strings.Contains(out, "===") {
		t.Error("single URL must not print a section header")
	}
	want := "crawlclimb: crawled https://example.com original_status=200 cb_status=200 token=normal bytes="
	if !strings.Contains(h.stderr.String(), want) {
		t.Errorf("stderr summary missing, got %q", h.stderr.String())
	}
	calls := h.fake.Calls()
	if len(calls) != 1 || calls[0].URL != "https://example.com" || calls[0].Store || calls[0].ForceJS {
		t.Errorf("unexpected params: %+v", calls)
	}
}

func TestCrawlQuietSuppressesSummary(t *testing.T) {
	h := newHarness(t)
	if code := h.run("-q", "crawl", "https://example.com"); code != ExitOK {
		t.Fatalf("exit %d", code)
	}
	if h.stderr.Len() != 0 {
		t.Errorf("expected empty stderr, got %q", h.stderr.String())
	}
}

func TestCrawlJSON(t *testing.T) {
	h := newHarness(t)
	h.fake.crawl = func(_ context.Context, p crawlbase.CrawlParams) (*crawlbase.CrawlResult, error) {
		r := okResult(p)
		r.ScreenshotURL = "https://shots/1.png"
		r.FinalURL = "https://example.com/"
		return r, nil
	}
	if code := h.run("--json", "crawl", "--screenshot", "https://example.com"); code != ExitOK {
		t.Fatalf("exit %d, stderr: %s", code, h.stderr.String())
	}
	var obj map[string]any
	if err := json.Unmarshal(h.stdout.Bytes(), &obj); err != nil {
		t.Fatalf("stdout is not one JSON object: %v\n%s", err, h.stdout.String())
	}
	if obj["ok"] != true || obj["url"] != "https://example.com" || obj["token_type"] != "js" {
		t.Errorf("unexpected object: %v", obj)
	}
	if obj["screenshot_url"] != "https://shots/1.png" || obj["final_url"] != "https://example.com/" {
		t.Errorf("missing crawl result fields: %v", obj)
	}
	if _, ok := obj["body"]; !ok {
		t.Error("body must be present")
	}
	if obj["truncated"] != false || obj["body_length"].(float64) <= 0 {
		t.Errorf("truncated/body_length wrong: %v", obj)
	}
	if !strings.Contains(h.stderr.String(), "screenshot_url=https://shots/1.png") {
		t.Errorf("summary should carry screenshot_url: %q", h.stderr.String())
	}
}

func TestCrawlStoreBlock(t *testing.T) {
	h := newHarness(t)
	if code := h.run("crawl", "--store", "https://example.com"); code != ExitOK {
		t.Fatalf("exit %d", code)
	}
	out := h.stdout.String()
	for _, want := range []string{
		"Stored https://example.com in Crawlbase Cloud Storage\n",
		"RID: rid-example.com\n",
		"Token: normal\n",
		"stored_at: 2026-09-12T10:00:00Z\n",
		"original_status: 200\n",
		"cb_status: 200\n",
		"storage_url: https://api.crawlbase.com/storage?rid=rid-example.com\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("metadata block missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "<html>") {
		t.Error("body must not be printed with --store")
	}
	if !h.fake.Calls()[0].Store {
		t.Error("Store must be passed to the client")
	}

	// JSON: body omitted.
	h = newHarness(t)
	if code := h.run("--json", "crawl", "--store", "https://example.com"); code != ExitOK {
		t.Fatalf("exit %d", code)
	}
	var obj map[string]any
	if err := json.Unmarshal(h.stdout.Bytes(), &obj); err != nil {
		t.Fatal(err)
	}
	if _, ok := obj["body"]; ok {
		t.Error("body must be omitted with --store")
	}
	if obj["rid"] != "rid-example.com" {
		t.Errorf("rid missing: %v", obj)
	}
}

func TestCrawlTruncation(t *testing.T) {
	h := newHarness(t)
	h.fake.crawl = func(_ context.Context, p crawlbase.CrawlParams) (*crawlbase.CrawlResult, error) {
		r := okResult(p)
		r.Body = strings.Repeat("x", 100)
		return r, nil
	}
	if code := h.run("crawl", "--max-chars", "10", "https://example.com"); code != ExitOK {
		t.Fatalf("exit %d", code)
	}
	want := strings.Repeat("x", 10) + "\n\n[Content truncated: showing 10 of 100 characters]\n"
	if h.stdout.String() != want {
		t.Errorf("got %q want %q", h.stdout.String(), want)
	}

	h = newHarness(t)
	h.fake.crawl = func(_ context.Context, p crawlbase.CrawlParams) (*crawlbase.CrawlResult, error) {
		r := okResult(p)
		r.Body = strings.Repeat("x", 100)
		return r, nil
	}
	if code := h.run("--json", "crawl", "--max-chars", "10", "https://example.com"); code != ExitOK {
		t.Fatalf("exit %d", code)
	}
	var obj map[string]any
	if err := json.Unmarshal(h.stdout.Bytes(), &obj); err != nil {
		t.Fatal(err)
	}
	if obj["truncated"] != true || obj["body_length"].(float64) != 100 {
		t.Errorf("truncated/body_length wrong: %v", obj)
	}
}

func TestCrawlOutputFile(t *testing.T) {
	h := newHarness(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "page.html")
	if code := h.run("crawl", "-o", file, "https://example.com"); code != ExitOK {
		t.Fatalf("exit %d, stderr: %s", code, h.stderr.String())
	}
	if h.stdout.Len() != 0 {
		t.Errorf("stdout must be empty when writing to a file, got %q", h.stdout.String())
	}
	data, err := os.ReadFile(file)
	if err != nil || !strings.HasPrefix(string(data), "<html>") {
		t.Errorf("file not written: %v %q", err, data)
	}
	if !strings.Contains(h.stderr.String(), " saved="+file) {
		t.Errorf("summary should mention saved path: %q", h.stderr.String())
	}
}

func TestCrawlOutputFileJSON(t *testing.T) {
	h := newHarness(t)
	file := filepath.Join(t.TempDir(), "page.html")
	if code := h.run("--json", "crawl", "-o", file, "https://example.com"); code != ExitOK {
		t.Fatalf("exit %d", code)
	}
	var obj map[string]any
	if err := json.Unmarshal(h.stdout.Bytes(), &obj); err != nil {
		t.Fatal(err)
	}
	if _, ok := obj["body"]; ok {
		t.Error("body must be omitted when written to a file")
	}
	if obj["path"] != file {
		t.Errorf("path=%v want %s", obj["path"], file)
	}
}

func TestCrawlMultiURLDirectory(t *testing.T) {
	h := newHarness(t)
	dir := t.TempDir()
	code := h.run("crawl", "-o", dir, "https://example.com/a/b?x=1", "https://other.org")
	if code != ExitOK {
		t.Fatalf("exit %d, stderr: %s", code, h.stderr.String())
	}
	for _, name := range []string{"example.com_a_b.html", "other.org.html"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("expected %s: %v", name, err)
		}
	}
	out := h.stdout.String()
	if out != "=== https://example.com/a/b?x=1 ===\n=== https://other.org ===\n" {
		t.Errorf("unexpected stdout: %q", out)
	}
}

func TestCrawlMultiURLOutputMustBeDir(t *testing.T) {
	h := newHarness(t)
	code := h.run("crawl", "-o", filepath.Join(t.TempDir(), "nope.html"), "https://a.com", "https://b.com")
	if code != ExitUsage {
		t.Fatalf("exit %d want %d", code, ExitUsage)
	}
	if len(h.fake.Calls()) != 0 {
		t.Error("no request must be made on usage error")
	}
}

func TestCrawlMultiURLOrderWithConcurrency(t *testing.T) {
	h := newHarness(t)
	urls := []string{"https://u1.com", "https://u2.com", "https://u3.com", "https://u4.com"}
	h.fake.crawl = func(_ context.Context, p crawlbase.CrawlParams) (*crawlbase.CrawlResult, error) {
		// Later URLs finish first.
		for i, u := range urls {
			if u == p.URL {
				time.Sleep(time.Duration(len(urls)-i) * 15 * time.Millisecond)
			}
		}
		return okResult(p), nil
	}
	args := append([]string{"--json", "crawl", "--concurrency", "4"}, urls...)
	if code := h.run(args...); code != ExitOK {
		t.Fatalf("exit %d", code)
	}
	lines := strings.Split(strings.TrimSpace(h.stdout.String()), "\n")
	if len(lines) != len(urls) {
		t.Fatalf("want %d lines, got %d", len(urls), len(lines))
	}
	for i, line := range lines {
		var obj map[string]any
		if err := json.Unmarshal([]byte(line), &obj); err != nil {
			t.Fatal(err)
		}
		if obj["url"] != urls[i] {
			t.Errorf("line %d: url=%v want %s", i, obj["url"], urls[i])
		}
	}
}

func TestCrawlPartialFailure(t *testing.T) {
	h := newHarness(t)
	h.fake.crawl = func(_ context.Context, p crawlbase.CrawlParams) (*crawlbase.CrawlResult, error) {
		if p.URL == "https://bad.com" {
			return nil, apiErr("blocked", 503, 403)
		}
		return okResult(p), nil
	}
	code := h.run("crawl", "https://good.com", "https://bad.com")
	if code != ExitRequest {
		t.Fatalf("exit %d want %d", code, ExitRequest)
	}
	out := h.stdout.String()
	if !strings.Contains(out, "=== https://good.com ===\n<html>") {
		t.Errorf("good result missing: %q", out)
	}
	if !strings.Contains(out, "=== https://bad.com === FAILED: crawlbase: crawl: blocked") {
		t.Errorf("failure marker missing: %q", out)
	}
	errs := h.stderr.String()
	if !strings.Contains(errs, "crawlclimb: error: https://bad.com: crawlbase: crawl: blocked") {
		t.Errorf("per-URL error line missing: %q", errs)
	}
	if !strings.Contains(errs, "crawlclimb: error: 1 of 2 URLs failed") {
		t.Errorf("summary error missing: %q", errs)
	}
}

func TestCrawlFailureJSON(t *testing.T) {
	h := newHarness(t)
	h.fake.crawl = func(context.Context, crawlbase.CrawlParams) (*crawlbase.CrawlResult, error) {
		return nil, apiErr("blocked", 503, 403)
	}
	if code := h.run("--json", "crawl", "https://bad.com"); code != ExitRequest {
		t.Fatalf("exit %d", code)
	}
	var obj map[string]any
	if err := json.Unmarshal(h.stdout.Bytes(), &obj); err != nil {
		t.Fatalf("%v: %s", err, h.stdout.String())
	}
	e := obj["error"].(map[string]any)
	if obj["ok"] != false || obj["url"] != "https://bad.com" || e["message"] != "blocked" || e["cb_status"].(float64) != 503 || e["original_status"].(float64) != 403 {
		t.Errorf("unexpected failure envelope: %v", obj)
	}
}

func TestCrawlUsageErrors(t *testing.T) {
	cases := [][]string{
		{"crawl", "not-a-url"},
		{"crawl", "ftp://example.com"},
		{"crawl", "--device", "phone", "https://example.com"},
		{"crawl", "--concurrency", "0", "https://example.com"},
		{"crawl", "--concurrency", "21", "https://example.com"},
		{"crawl", "--param", "novalue", "https://example.com"},
		{"crawl", "--bogus", "https://example.com"},
		{"crawl"},
		{"crawl", "https://ok.com", "nope"},
	}
	for _, args := range cases {
		h := newHarness(t)
		if code := h.run(args...); code != ExitUsage {
			t.Errorf("%v: exit %d want %d (stderr %q)", args, code, ExitUsage, h.stderr.String())
		}
		if len(h.fake.Calls()) != 0 {
			t.Errorf("%v: no request must be made", args)
		}
		if !strings.Contains(h.stderr.String(), "crawlclimb: error:") {
			t.Errorf("%v: expected error line, got %q", args, h.stderr.String())
		}
	}
}

func TestCrawlMissingTokens(t *testing.T) {
	h := newHarness(t)
	t.Setenv("CRAWLBASE_TOKEN", "")
	if code := h.run("crawl", "https://example.com"); code != ExitConfig {
		t.Errorf("normal token missing: exit %d want %d", code, ExitConfig)
	}
	if len(h.fake.Calls()) != 0 {
		t.Error("no request must be made")
	}

	h = newHarness(t)
	t.Setenv("CRAWLBASE_JS_TOKEN", "")
	if code := h.run("crawl", "--device", "mobile", "https://example.com"); code != ExitConfig {
		t.Errorf("js token missing: exit %d want %d", code, ExitConfig)
	}

	// Token error surfaced by the client during the batch still exits 3.
	h = newHarness(t)
	h.fake.crawl = func(context.Context, crawlbase.CrawlParams) (*crawlbase.CrawlResult, error) {
		return nil, crawlbase.ErrJSTokenRequired
	}
	if code := h.run("crawl", "https://example.com"); code != ExitConfig {
		t.Errorf("client token error: exit %d want %d", code, ExitConfig)
	}

	// Flags override env.
	h = newHarness(t)
	t.Setenv("CRAWLBASE_TOKEN", "")
	if code := h.run("--token", "flag-token", "crawl", "https://example.com"); code != ExitOK {
		t.Errorf("--token: exit %d", code)
	}
}

func TestCrawlFlagsReachClient(t *testing.T) {
	h := newHarness(t)
	code := h.run("crawl",
		"--user-agent", "UA/1", "--device", "tablet", "--country", "US",
		"--ajax-wait", "1500", "--page-wait", "2000", "--screenshot", "--js",
		"--param", "proxy_pool=residential", "--param", "custom_flag=1", "--param", "k=v=w",
		"https://example.com")
	if code != ExitOK {
		t.Fatalf("exit %d, stderr: %s", code, h.stderr.String())
	}
	p := h.fake.Calls()[0]
	if p.UserAgent != "UA/1" || p.Device != "tablet" || p.Country != "US" || !p.Screenshot || !p.ForceJS {
		t.Errorf("unexpected params: %+v", p)
	}
	if p.AjaxWait == nil || *p.AjaxWait != 1500 || p.PageWait == nil || *p.PageWait != 2000 {
		t.Errorf("waits not set: %+v", p)
	}
	if p.Extra["proxy_pool"] != "residential" || p.Extra["custom_flag"] != "1" || p.Extra["k"] != "v=w" {
		t.Errorf("--param passthrough wrong: %v", p.Extra)
	}
	q := p.Query()
	if q["proxy_pool"] != "residential" || q["device"] != "tablet" {
		t.Errorf("Query() missing passthrough: %v", q)
	}

	// Unset waits stay nil (a 0 wait would not count anyway).
	h = newHarness(t)
	if code := h.run("crawl", "https://example.com"); code != ExitOK {
		t.Fatal(code)
	}
	if p := h.fake.Calls()[0]; p.AjaxWait != nil || p.PageWait != nil || p.Extra != nil {
		t.Errorf("expected nil optional fields: %+v", p)
	}
}

func TestCrawlHelpHasExamples(t *testing.T) {
	h := newHarness(t)
	if code := h.run("crawl", "--help"); code != ExitOK {
		t.Fatal(code)
	}
	out := h.stdout.String()
	for _, want := range []string{"Examples:", "crawlclimb crawl https://example.com", "--json", "token"} {
		if !strings.Contains(out, want) {
			t.Errorf("help missing %q", want)
		}
	}
}

func TestCrawlOutputWriteError(t *testing.T) {
	h := newHarness(t)
	if code := h.run("crawl", "-o", blockedPath(t, "page.html"), "https://example.com"); code != ExitRequest {
		t.Fatalf("exit %d, want %d", code, ExitRequest)
	}
	if h.stdout.Len() != 0 {
		t.Errorf("stdout = %q", h.stdout.String())
	}
	if !strings.Contains(h.stderr.String(), "write output:") {
		t.Errorf("stderr = %q", h.stderr.String())
	}
}
