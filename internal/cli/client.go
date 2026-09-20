package cli

import (
	"context"

	"github.com/henryrivera/crawlclimb/internal/crawlbase"
)

// Crawler is the subset of *crawlbase.Client the commands depend on.
// Tests supply a fake; production uses the real client.
type Crawler interface {
	Crawl(ctx context.Context, p crawlbase.CrawlParams) (*crawlbase.CrawlResult, error)
	StorageGet(ctx context.Context, p crawlbase.StorageGetParams) (*crawlbase.StorageItem, error)
	StorageDelete(ctx context.Context, rid string, useJS bool) (map[string]any, error)
	StorageList(ctx context.Context, p crawlbase.StorageListParams) (*crawlbase.StorageListResult, error)
	StorageCount(ctx context.Context, useJS bool) (int, error)
	StorageBulkGet(ctx context.Context, p crawlbase.StorageBulkGetParams) ([]crawlbase.StorageItem, error)
	StorageBulkDelete(ctx context.Context, rids []string, useJS bool) ([]crawlbase.BulkDeleteResult, error)
}

var _ Crawler = (*crawlbase.Client)(nil)
