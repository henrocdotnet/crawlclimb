package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henryrivera/crawlclimb/internal/crawlbase"
)

func TestMarkdownText(t *testing.T) {
	h := newHarness(t)
	if code := h.run("markdown", "https://example.com"); code != ExitOK {
		t.Fatalf("exit %d, stderr: %s", code, h.stderr.String())
	}
	out := h.stdout.String()
	if !strings.HasPrefix(out, "# T https://example.com\n\n**Summary:** ") {
		t.Errorf("unexpected header: %q", out)
	}
	if !strings.Contains(out, "# Hello") || !strings.Contains(out, "Body of https://example.com.") {
		t.Errorf("content missing: %q", out)
	}
	if strings.Contains(out, "<html>") || strings.Contains(out, "<p>") {
		t.Errorf("html leaked: %q", out)
	}
	if !strings.HasSuffix(out, "\n") {
		t.Error("output should end with newline")
	}
	if !strings.Contains(h.stderr.String(), "crawlclimb: crawled https://example.com original_status=200 cb_status=200 token=normal bytes=") {
		t.Errorf("summary missing: %q", h.stderr.String())
	}
	if p := h.fake.Calls()[0]; p.Store || p.ForceJS || p.Screenshot {
		t.Errorf("unexpected params: %+v", p)
	}
}

func TestMarkdownJSON(t *testing.T) {
	h := newHarness(t)
	if code := h.run("--json", "markdown", "https://example.com"); code != ExitOK {
		t.Fatalf("exit %d", code)
	}
	var obj map[string]any
	if err := json.Unmarshal(h.stdout.Bytes(), &obj); err != nil {
		t.Fatalf("%v: %s", err, h.stdout.String())
	}
	if obj["ok"] != true || obj["url"] != "https://example.com" || obj["title"] != "T https://example.com" {
		t.Errorf("unexpected object: %v", obj)
	}
	md, _ := obj["markdown"].(string)
	if !strings.Contains(md, "Body of https://example.com.") {
		t.Errorf("markdown missing: %v", obj)
	}
	if obj["excerpt"] == "" || obj["length"].(float64) <= 0 || obj["truncated"] != false {
		t.Errorf("excerpt/length/truncated wrong: %v", obj)
	}
	if obj["token_type"] != "normal" || obj["original_status"].(float64) != 200 || obj["cb_status"].(float64) != 200 {
		t.Errorf("status fields wrong: %v", obj)
	}
	for _, absent := range []string{"body", "rid", "path"} {
		if _, ok := obj[absent]; ok {
			t.Errorf("%s must be omitted", absent)
		}
	}
}

func TestMarkdownStore(t *testing.T) {
	h := newHarness(t)
	if code := h.run("markdown", "--store", "https://example.com"); code != ExitOK {
		t.Fatalf("exit %d", code)
	}
	out := h.stdout.String()
	if !strings.HasPrefix(out, "Stored https://example.com in Crawlbase Cloud Storage\nRID: rid-example.com\n") {
		t.Errorf("metadata block missing: %q", out)
	}
	if strings.Contains(out, "# T ") {
		t.Error("markdown must not be rendered with --store")
	}

	h = newHarness(t)
	if code := h.run("--json", "markdown", "--store", "https://example.com"); code != ExitOK {
		t.Fatalf("exit %d", code)
	}
	var obj map[string]any
	if err := json.Unmarshal(h.stdout.Bytes(), &obj); err != nil {
		t.Fatal(err)
	}
	if obj["rid"] != "rid-example.com" || obj["stored_at"] != "2026-09-12T10:00:00Z" {
		t.Errorf("stored fields missing: %v", obj)
	}
	if _, ok := obj["markdown"]; ok {
		t.Error("markdown must be omitted with --store")
	}
}

func TestMarkdownTruncation(t *testing.T) {
	h := newHarness(t)
	h.fake.crawl = func(_ context.Context, p crawlbase.CrawlParams) (*crawlbase.CrawlResult, error) {
		r := okResult(p)
		r.Body = "<html><head><title>Long</title></head><body><main><p>" + strings.Repeat("word ", 200) + "</p></main></body></html>"
		return r, nil
	}
	if code := h.run("markdown", "--max-chars", "20", "https://example.com"); code != ExitOK {
		t.Fatalf("exit %d", code)
	}
	out := h.stdout.String()
	if !strings.Contains(out, "\n\n[Content truncated: showing 20 of ") {
		t.Errorf("truncation marker missing: %q", out)
	}

	h = newHarness(t)
	h.fake.crawl = func(_ context.Context, p crawlbase.CrawlParams) (*crawlbase.CrawlResult, error) {
		r := okResult(p)
		r.Body = "<html><body><main><p>" + strings.Repeat("word ", 200) + "</p></main></body></html>"
		return r, nil
	}
	if code := h.run("--json", "markdown", "--max-chars", "20", "https://example.com"); code != ExitOK {
		t.Fatalf("exit %d", code)
	}
	var obj map[string]any
	if err := json.Unmarshal(h.stdout.Bytes(), &obj); err != nil {
		t.Fatal(err)
	}
	if obj["truncated"] != true || obj["length"].(float64) < 900 {
		t.Errorf("truncated/length wrong: %v", obj)
	}
	if !strings.Contains(obj["markdown"].(string), "[Content truncated: showing 20 of ") {
		t.Errorf("json markdown should carry the marker: %v", obj["markdown"])
	}

	// --max-chars 0 is unlimited.
	h = newHarness(t)
	h.fake.crawl = func(_ context.Context, p crawlbase.CrawlParams) (*crawlbase.CrawlResult, error) {
		r := okResult(p)
		r.Body = "<html><body><main><p>" + strings.Repeat("word ", 20000) + "</p></main></body></html>"
		return r, nil
	}
	if code := h.run("markdown", "--max-chars", "0", "https://example.com"); code != ExitOK {
		t.Fatalf("exit %d", code)
	}
	if strings.Contains(h.stdout.String(), "[Content truncated") {
		t.Error("--max-chars 0 must not truncate")
	}
}

func TestMarkdownDefaultLimit(t *testing.T) {
	h := newHarness(t)
	h.fake.crawl = func(_ context.Context, p crawlbase.CrawlParams) (*crawlbase.CrawlResult, error) {
		r := okResult(p)
		r.Body = "<html><body><main><p>" + strings.Repeat("word ", 20000) + "</p></main></body></html>"
		return r, nil
	}
	if code := h.run("markdown", "https://example.com"); code != ExitOK {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(h.stdout.String(), "[Content truncated: showing 50000 of ") {
		t.Error("default 50000 limit not applied")
	}
}

func TestMarkdownOutputFileAndDir(t *testing.T) {
	h := newHarness(t)
	file := filepath.Join(t.TempDir(), "a.md")
	if code := h.run("markdown", "-o", file, "https://example.com"); code != ExitOK {
		t.Fatalf("exit %d", code)
	}
	data, err := os.ReadFile(file)
	if err != nil || !strings.HasPrefix(string(data), "# T https://example.com") {
		t.Errorf("file not written: %v %q", err, data)
	}
	if h.stdout.Len() != 0 {
		t.Errorf("stdout must be empty, got %q", h.stdout.String())
	}

	h = newHarness(t)
	dir := t.TempDir()
	if code := h.run("--json", "markdown", "-o", dir, "https://a.com/x", "https://b.com"); code != ExitOK {
		t.Fatalf("exit %d, stderr: %s", code, h.stderr.String())
	}
	for _, name := range []string{"a.com_x.md", "b.com.md"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("expected %s: %v", name, err)
		}
	}
	lines := strings.Split(strings.TrimSpace(h.stdout.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("want 2 lines, got %q", h.stdout.String())
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &obj); err != nil {
		t.Fatal(err)
	}
	if obj["path"] != filepath.Join(dir, "a.com_x.md") {
		t.Errorf("path=%v", obj["path"])
	}
	if _, ok := obj["markdown"]; ok {
		t.Error("markdown must be omitted when written to a file")
	}
}

func TestMarkdownMultiFailureContinues(t *testing.T) {
	h := newHarness(t)
	h.fake.crawl = func(_ context.Context, p crawlbase.CrawlParams) (*crawlbase.CrawlResult, error) {
		if p.URL == "https://a.com" {
			return nil, apiErr("nope", 500, 0)
		}
		return okResult(p), nil
	}
	if code := h.run("markdown", "https://a.com", "https://b.com"); code != ExitRequest {
		t.Fatalf("exit %d", code)
	}
	out := h.stdout.String()
	if !strings.HasPrefix(out, "=== https://a.com === FAILED: crawlbase: crawl: nope") {
		t.Errorf("failure marker first: %q", out)
	}
	if !strings.Contains(out, "=== https://b.com ===\n# T https://b.com") {
		t.Errorf("second result missing: %q", out)
	}
}

func TestMarkdownTokensAndFlags(t *testing.T) {
	h := newHarness(t)
	t.Setenv("CRAWLBASE_JS_TOKEN", "")
	if code := h.run("markdown", "--device", "mobile", "https://example.com"); code != ExitConfig {
		t.Errorf("exit %d want %d", code, ExitConfig)
	}
	if len(h.fake.Calls()) != 0 {
		t.Error("no request must be made")
	}

	h = newHarness(t)
	if code := h.run("markdown", "--js", "--user-agent", "UA", "--param", "country=DE", "https://example.com"); code != ExitOK {
		t.Fatalf("exit %d", code)
	}
	p := h.fake.Calls()[0]
	if !p.ForceJS || p.UserAgent != "UA" || p.Extra["country"] != "DE" {
		t.Errorf("unexpected params: %+v", p)
	}
	if !strings.Contains(h.stderr.String(), "token=js") {
		t.Errorf("summary should say token=js: %q", h.stderr.String())
	}

	h = newHarness(t)
	if code := h.run("markdown", "--device", "watch", "https://example.com"); code != ExitUsage {
		t.Errorf("bad device: exit %d", code)
	}
	h = newHarness(t)
	if code := h.run("markdown", "--help"); code != ExitOK || !strings.Contains(h.stdout.String(), "Examples:") {
		t.Errorf("help: exit %d", code)
	}
}
