package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/henryrivera/crawlclimb/internal/crawlbase"
)

// fakeCrawlClient implements Crawler for the crawl-family command tests.
// Storage methods are not exercised here and return errNotImpl.
type fakeCrawlClient struct {
	mu    sync.Mutex
	calls []crawlbase.CrawlParams
	crawl func(ctx context.Context, p crawlbase.CrawlParams) (*crawlbase.CrawlResult, error)
}

var errNotImpl = errors.New("not implemented in fakeCrawlClient")

func (f *fakeCrawlClient) Crawl(ctx context.Context, p crawlbase.CrawlParams) (*crawlbase.CrawlResult, error) {
	f.mu.Lock()
	f.calls = append(f.calls, p)
	f.mu.Unlock()
	if f.crawl == nil {
		return okResult(p), nil
	}
	return f.crawl(ctx, p)
}

func (f *fakeCrawlClient) StorageGet(context.Context, crawlbase.StorageGetParams) (*crawlbase.StorageItem, error) {
	return nil, errNotImpl
}

func (f *fakeCrawlClient) StorageDelete(context.Context, string, bool) (map[string]any, error) {
	return nil, errNotImpl
}

func (f *fakeCrawlClient) StorageList(context.Context, crawlbase.StorageListParams) (*crawlbase.StorageListResult, error) {
	return nil, errNotImpl
}

func (f *fakeCrawlClient) StorageCount(context.Context, bool) (int, error) { return 0, errNotImpl }

func (f *fakeCrawlClient) StorageBulkGet(context.Context, crawlbase.StorageBulkGetParams) ([]crawlbase.StorageItem, error) {
	return nil, errNotImpl
}

func (f *fakeCrawlClient) StorageBulkDelete(context.Context, []string, bool) ([]crawlbase.BulkDeleteResult, error) {
	return nil, errNotImpl
}

// Calls returns a copy of the recorded CrawlParams.
func (f *fakeCrawlClient) Calls() []crawlbase.CrawlParams {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]crawlbase.CrawlParams(nil), f.calls...)
}

// okResult builds a plausible successful crawl for p.
func okResult(p crawlbase.CrawlParams) *crawlbase.CrawlResult {
	tt := crawlbase.TokenNormal
	if p.NeedsJSToken() {
		tt = crawlbase.TokenJS
	}
	res := &crawlbase.CrawlResult{
		URL:            p.URL,
		Status:         200,
		OriginalStatus: 200,
		CBStatus:       200,
		TokenType:      tt,
		Body:           "<html><head><title>T " + p.URL + "</title></head><body><main><h1>Hello</h1><p>Body of " + p.URL + ".</p></main></body></html>",
	}
	if p.Store {
		res.RID = "rid-" + strings.TrimPrefix(p.URL, "https://")
		res.StoredAt = "2026-09-12T10:00:00Z"
		res.StorageURL = "https://api.crawlbase.com/storage?rid=" + res.RID
	}
	return res
}

// harness is a test App wired to bytes.Buffer streams and a fake client.
type harness struct {
	app    *App
	fake   *fakeCrawlClient
	stdout bytes.Buffer
	stderr bytes.Buffer
}

// newHarness builds an App with both tokens set through the environment
// (the root flags reset App.Token/JSToken to their defaults on every
// Execute, so env is the only stable way to inject them) and isolated
// from the developer's real CRAWLBASE_* variables. Tests that need a
// missing token call t.Setenv with "".
func newHarness(t *testing.T) *harness {
	t.Helper()
	t.Setenv("CRAWLBASE_TOKEN", "normal-token")
	t.Setenv("CRAWLBASE_JS_TOKEN", "js-token")
	t.Setenv("CRAWLCLIMB_DEBUG", "")
	h := &harness{fake: &fakeCrawlClient{}}
	h.app = &App{
		Stdin:   strings.NewReader(""),
		Version: "test",
		ClientFactory: func(*App) (Crawler, error) {
			return h.fake, nil
		},
	}
	h.app.Stdout = &h.stdout
	h.app.Stderr = &h.stderr
	return h
}

// run executes args and returns the exit code.
func (h *harness) run(args ...string) int {
	return Execute(context.Background(), h.app, args)
}

// apiErr builds a terminal crawl failure.
func apiErr(msg string, cb, orig int) error {
	return &crawlbase.APIError{Op: "crawl", Message: msg, Status: 200, CBStatus: cb, OriginalStatus: orig}
}

// errWriter fails every write, standing in for a closed stdout pipe.
type errWriter struct{}

var errBrokenPipe = errors.New("broken pipe")

func (errWriter) Write([]byte) (int, error) { return 0, errBrokenPipe }

// blockedPath returns a path whose parent is a regular file, so any write
// to it fails on every OS.
func blockedPath(t *testing.T, name string) string {
	t.Helper()
	parent := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(parent, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(parent, name)
}
