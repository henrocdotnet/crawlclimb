package cli

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/spf13/cobra"

	"github.com/henryrivera/crawlclimb/internal/crawlbase"
)

// validDevices are the values accepted by --device.
var validDevices = map[string]bool{"desktop": true, "mobile": true, "tablet": true}

// crawlFlags is the flag set shared by crawl, markdown and screenshot.
// Not every command binds every field; unbound fields stay zero.
type crawlFlags struct {
	userAgent   string
	device      string
	country     string
	js          bool
	store       bool
	output      string
	concurrency int
	params      []string

	extra map[string]string // parsed --param entries
}

// bindCommon registers the flags common to every crawl-family command.
func (f *crawlFlags) bindCommon(cmd *cobra.Command) {
	fl := cmd.Flags()
	fl.StringVar(&f.device, "device", "", "emulate device: desktop|mobile|tablet (needs JS token)")
	fl.BoolVar(&f.store, "store", false, "store the page in Crawlbase Cloud Storage and print metadata only")
	fl.StringVarP(&f.output, "output", "o", "", "write to this file (an existing directory when several URLs)")
	fl.IntVar(&f.concurrency, "concurrency", DefaultConcurrency, fmt.Sprintf("parallel URLs (1..%d)", MaxConcurrency))
	fl.StringArrayVar(&f.params, "param", nil, "raw Crawlbase query param key=value (repeatable)")
}

// bindUserAgentJS registers --user-agent and --js (crawl, markdown).
func (f *crawlFlags) bindUserAgentJS(cmd *cobra.Command) {
	fl := cmd.Flags()
	fl.StringVar(&f.userAgent, "user-agent", "", "custom User-Agent sent to the target")
	fl.BoolVar(&f.js, "js", false, "force the JavaScript token")
}

// validate checks flag values and parses --param. It returns usage errors.
func (f *crawlFlags) validate() error {
	if f.device != "" && !validDevices[f.device] {
		return usageErrorf("--device must be desktop, mobile or tablet, got %q", f.device)
	}
	if f.concurrency < 1 || f.concurrency > MaxConcurrency {
		return usageErrorf("--concurrency must be between 1 and %d", MaxConcurrency)
	}
	extra, err := parseParams(f.params)
	if err != nil {
		return err
	}
	f.extra = extra
	return nil
}

// apply copies the shared flags into p.
func (f *crawlFlags) apply(p *crawlbase.CrawlParams) {
	p.UserAgent = f.userAgent
	p.Device = f.device
	p.Country = f.country
	p.Store = f.store
	if f.js {
		p.ForceJS = true
	}
	if len(f.extra) > 0 {
		p.Extra = f.extra
	}
}

// parseParams turns key=value strings into a map.
func parseParams(items []string) (map[string]string, error) {
	if len(items) == 0 {
		return nil, nil
	}
	m := make(map[string]string, len(items))
	for _, it := range items {
		k, v, ok := strings.Cut(it, "=")
		if !ok || k == "" {
			return nil, usageErrorf("--param must be key=value, got %q", it)
		}
		m[k] = v
	}
	return m, nil
}

// prepareURLs validates every URL and the -o target before any request is
// made. With several URLs, output must be an existing directory.
func prepareURLs(urls []string, output string) error {
	for _, u := range urls {
		if err := ValidateURL(u); err != nil {
			return err
		}
	}
	if len(urls) > 1 && output != "" {
		if !isDir(output) {
			return usageErrorf("-o must be an existing directory when crawling several URLs: %s", output)
		}
	}
	return nil
}

// checkTokens fails fast with a configuration error when the token that p
// would select is not configured, so no request is attempted.
func (app *App) checkTokens(p crawlbase.CrawlParams) error {
	if p.NeedsJSToken() {
		if app.JSToken == "" {
			return crawlbase.ErrJSTokenRequired
		}
		return nil
	}
	if app.Token == "" {
		return crawlbase.ErrNormalTokenRequired
	}
	return nil
}

// runURLs processes urls through RunBatch and folds the per-URL outcomes
// into a single exit error. Per-URL failures are already printed by
// RunBatch, so the returned error carries only the summary. A missing
// token anywhere makes the whole run a configuration error.
func (app *App) runURLs(ctx context.Context, urls []string, concurrency int, work func(ctx context.Context, url string) BatchResult) error {
	var mu sync.Mutex
	configErr := false
	wrapped := func(ctx context.Context, u string) BatchResult {
		res := work(ctx, u)
		if res.Err != nil && ExitCode(res.Err) == ExitConfig {
			mu.Lock()
			configErr = true
			mu.Unlock()
		}
		return res
	}
	failures := app.RunBatch(ctx, urls, concurrency, wrapped)
	if failures == 0 {
		return nil
	}
	code := ExitRequest
	if configErr {
		code = ExitConfig
	}
	err := fmt.Errorf("%d of %d URLs failed", failures, len(urls))
	if len(urls) == 1 {
		// RunBatch already printed the per-URL error; a second line would
		// only repeat it.
		return silentExit(code, err)
	}
	return withCode(code, err)
}

// summaryTail returns the optional " saved=<path>" suffix for summaries.
func summaryTail(path string) string {
	if path == "" {
		return ""
	}
	return " saved=" + path
}

// isDir reports whether path is an existing directory.
func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
