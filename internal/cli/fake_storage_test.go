package cli

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/henryrivera/crawlclimb/internal/crawlbase"
)

var errStorageNotImpl = errors.New("not implemented in fakeStorageClient")

// fakeStorageClient implements Crawler for the storage command tests: each
// method returns the configured value and records what it was called with.
type fakeStorageClient struct {
	item      *crawlbase.StorageItem
	getErr    error
	getParams []crawlbase.StorageGetParams

	deleteResp  map[string]any
	deleteErr   error
	deletedRIDs []string
	deleteJS    []bool

	list       *crawlbase.StorageListResult
	listErr    error
	listParams []crawlbase.StorageListParams

	count    int
	countErr error
	countJS  []bool

	bulkItems  []crawlbase.StorageItem
	bulkErr    error
	bulkParams []crawlbase.StorageBulkGetParams

	bulkDel     []crawlbase.BulkDeleteResult
	bulkDelErr  error
	bulkDelRIDs [][]string
	bulkDelJS   []bool
}

func (f *fakeStorageClient) Crawl(context.Context, crawlbase.CrawlParams) (*crawlbase.CrawlResult, error) {
	return nil, errStorageNotImpl
}

func (f *fakeStorageClient) StorageGet(_ context.Context, p crawlbase.StorageGetParams) (*crawlbase.StorageItem, error) {
	f.getParams = append(f.getParams, p)
	if f.getErr != nil {
		return nil, f.getErr
	}
	return f.item, nil
}

func (f *fakeStorageClient) StorageDelete(_ context.Context, rid string, useJS bool) (map[string]any, error) {
	f.deletedRIDs = append(f.deletedRIDs, rid)
	f.deleteJS = append(f.deleteJS, useJS)
	if f.deleteErr != nil {
		return nil, f.deleteErr
	}
	return f.deleteResp, nil
}

func (f *fakeStorageClient) StorageList(_ context.Context, p crawlbase.StorageListParams) (*crawlbase.StorageListResult, error) {
	f.listParams = append(f.listParams, p)
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.list, nil
}

func (f *fakeStorageClient) StorageCount(_ context.Context, useJS bool) (int, error) {
	f.countJS = append(f.countJS, useJS)
	if f.countErr != nil {
		return 0, f.countErr
	}
	return f.count, nil
}

func (f *fakeStorageClient) StorageBulkGet(_ context.Context, p crawlbase.StorageBulkGetParams) ([]crawlbase.StorageItem, error) {
	f.bulkParams = append(f.bulkParams, p)
	if f.bulkErr != nil {
		return nil, f.bulkErr
	}
	return f.bulkItems, nil
}

func (f *fakeStorageClient) StorageBulkDelete(_ context.Context, rids []string, useJS bool) ([]crawlbase.BulkDeleteResult, error) {
	f.bulkDelRIDs = append(f.bulkDelRIDs, append([]string(nil), rids...))
	f.bulkDelJS = append(f.bulkDelJS, useJS)
	if f.bulkDelErr != nil {
		return nil, f.bulkDelErr
	}
	return f.bulkDel, nil
}

// testSkillMD stands in for the embedded skill document.
const testSkillMD = "---\nname: crawlclimb\n---\n\n# crawlclimb\n\ntest skill body\n"

// storageHarness is a test App wired to buffers and a fakeStorageClient.
type storageHarness struct {
	app    *App
	fake   *fakeStorageClient
	stdout bytes.Buffer
	stderr bytes.Buffer
}

// newStorageHarness builds an App with both tokens set, stdin preloaded
// with stdin, and the environment isolated from real CRAWLBASE_* variables.
func newStorageHarness(t *testing.T, stdin string) *storageHarness {
	t.Helper()
	t.Setenv("CRAWLBASE_TOKEN", "")
	t.Setenv("CRAWLBASE_JS_TOKEN", "")
	t.Setenv("CRAWLCLIMB_DEBUG", "")
	h := &storageHarness{fake: &fakeStorageClient{}}
	h.app = &App{
		Stdin:   strings.NewReader(stdin),
		Version: "test",
		Token:   "normal-token",
		JSToken: "js-token",
		SkillMD: []byte(testSkillMD),
		ClientFactory: func(*App) (Crawler, error) {
			return h.fake, nil
		},
	}
	h.app.Stdout = &h.stdout
	h.app.Stderr = &h.stderr
	return h
}

func (h *storageHarness) run(args ...string) int {
	return Execute(context.Background(), h.app, args)
}

// sampleStorageItem is a small stored record used across the tests.
func sampleStorageItem(rid, url, title string) crawlbase.StorageItem {
	return crawlbase.StorageItem{
		RID:            rid,
		URL:            url,
		StoredAt:       "2026-09-12T10:00:00Z",
		OriginalStatus: 200,
		CBStatus:       200,
		Body: "<html><head><title>" + title + "</title></head><body><main><h1>" + title +
			"</h1><p>Hello from " + url + ". This is the stored body.</p></main></body></html>",
	}
}
