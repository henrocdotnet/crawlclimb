package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/henryrivera/crawlclimb/internal/crawlbase"
	"github.com/henryrivera/crawlclimb/internal/imageutil"
)

// screenshotJSON is the --json shape of one screenshot result.
type screenshotJSON struct {
	OK             bool                `json:"ok"`
	URL            string              `json:"url"`
	Path           string              `json:"path,omitempty"`
	Width          int                 `json:"width,omitempty"`
	Height         int                 `json:"height,omitempty"`
	Bytes          int                 `json:"bytes,omitempty"`
	ScreenshotURL  string              `json:"screenshot_url"`
	ScreenshotRID  string              `json:"screenshot_rid,omitempty"`
	OriginalStatus int                 `json:"original_status"`
	CBStatus       int                 `json:"cb_status"`
	TokenType      crawlbase.TokenType `json:"token_type"`
	FinalURL       string              `json:"final_url,omitempty"`
	RID            string              `json:"rid,omitempty"`
	StoredAt       string              `json:"stored_at,omitempty"`
	StorageURL     string              `json:"storage_url,omitempty"`
}

// missingJSTokenError carries the reference server's wording while still
// matching crawlbase.ErrJSTokenRequired via errors.Is.
type missingJSTokenError struct{}

func (missingJSTokenError) Error() string {
	return "JavaScript token (CRAWLBASE_JS_TOKEN) is required for screenshots but not configured"
}

func (missingJSTokenError) Unwrap() error { return crawlbase.ErrJSTokenRequired }

// now is swapped in tests for deterministic file names.
var now = time.Now

func newScreenshotCmd(app *App) *cobra.Command {
	var (
		f            crawlFlags
		pageWait     int
		mode         string
		width        int
		height       int
		urlOnly      bool
		maxDimension int
	)
	cmd := &cobra.Command{
		Use:   "screenshot <url>...",
		Short: "Capture a page screenshot to a file",
		Long: `Render one or more URLs with the JavaScript token, download the
screenshot and save it as a file. Prints the absolute path, dimensions
and byte size, then the temporary screenshot URL (expires in ~1h).

Tokens: always the JavaScript token; exit 3 when it is not configured.
--store keeps the underlying HTML page (not the image) in Cloud Storage
under the JS token and prints the metadata block first.

Examples:
  crawlclimb screenshot https://example.com
  crawlclimb screenshot --mode viewport --width 1280 --height 800 -o hero.jpg https://example.com
  crawlclimb screenshot --url-only https://example.com
  crawlclimb screenshot -o shots/ https://a.com https://b.com

Default file name: screenshot-<host>-<YYYYMMDD-HHMMSS>.<ext> in the
current directory; -o names the file, or an existing directory when
several URLs are given. Images wider or taller than --max-dimension are
scaled down and re-encoded as JPEG. --json prints one object per URL:
ok, url, path, width, height, bytes, screenshot_url, screenshot_rid, rid, stored_at,
token_type, original_status, cb_status.`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, urls []string) error {
			if err := f.validate(); err != nil {
				return err
			}
			if mode != "" && mode != "fullpage" && mode != "viewport" {
				return usageErrorf("--mode must be fullpage or viewport, got %q", mode)
			}
			if maxDimension < 0 {
				return usageErrorf("--max-dimension must be >= 0")
			}
			if err := prepareURLs(urls, f.output); err != nil {
				return err
			}
			if app.JSToken == "" {
				return missingJSTokenError{}
			}
			base := crawlbase.CrawlParams{Screenshot: true, ForceJS: true, Mode: mode}
			f.apply(&base)
			if cmd.Flags().Changed("page-wait") {
				base.PageWait = &pageWait
			}
			if cmd.Flags().Changed("width") {
				base.Width = &width
			}
			if cmd.Flags().Changed("height") {
				base.Height = &height
			}
			client, err := app.Client()
			if err != nil {
				return err
			}
			httpClient := &http.Client{Timeout: app.Timeout}
			opts := screenshotOpts{store: f.store, output: f.output, urlOnly: urlOnly, maxDimension: maxDimension, httpClient: httpClient}
			work := func(ctx context.Context, u string) BatchResult {
				p := base
				p.URL = u
				res, err := client.Crawl(ctx, p)
				if err != nil {
					return BatchResult{Err: err}
				}
				return app.screenshotResult(ctx, res, opts)
			}
			return app.runURLs(cmd.Context(), urls, f.concurrency, work)
		},
	}
	f.bindCommon(cmd)
	fl := cmd.Flags()
	fl.IntVar(&pageWait, "page-wait", 0, "wait after load in ms before capturing")
	fl.StringVar(&mode, "mode", "", "capture mode: fullpage (default) or viewport")
	fl.IntVar(&width, "width", 0, "viewport width in px (with --mode viewport)")
	fl.IntVar(&height, "height", 0, "viewport height in px (with --mode viewport)")
	fl.BoolVar(&urlOnly, "url-only", false, "do not download; print only the screenshot URL")
	fl.IntVar(&maxDimension, "max-dimension", DefaultMaxDimension, "scale images whose width or height exceeds this (0 = never)")
	return cmd
}

// screenshotOpts bundles the per-run screenshot settings.
type screenshotOpts struct {
	store        bool
	output       string
	urlOnly      bool
	maxDimension int
	httpClient   *http.Client
}

// screenshotResult downloads and saves the screenshot for one crawl.
func (app *App) screenshotResult(ctx context.Context, res *crawlbase.CrawlResult, o screenshotOpts) BatchResult {
	if res.ScreenshotURL == "" {
		return BatchResult{Err: requestErrorf("no screenshot URL returned. Please ensure you have a valid JavaScript token configured")}
	}
	out := screenshotJSON{
		OK:             true,
		URL:            res.URL,
		ScreenshotURL:  res.ScreenshotURL,
		ScreenshotRID:  res.ScreenshotRID,
		OriginalStatus: res.OriginalStatus,
		CBStatus:       res.CBStatus,
		TokenType:      res.TokenType,
		FinalURL:       res.FinalURL,
		RID:            res.RID,
		StoredAt:       res.StoredAt,
		StorageURL:     res.StorageURL,
	}
	if !o.urlOnly {
		if err := app.saveScreenshot(ctx, res, o, &out); err != nil {
			return BatchResult{Err: err}
		}
	}
	return BatchResult{Emit: func() error { return app.emitScreenshot(res, out, o.store) }}
}

// saveScreenshot downloads, resizes and writes the image, recording its
// path, size and dimensions in out.
func (app *App) saveScreenshot(ctx context.Context, res *crawlbase.CrawlResult, o screenshotOpts, out *screenshotJSON) error {
	data, _, err := imageutil.Download(ctx, o.httpClient, res.ScreenshotURL)
	if err != nil {
		return requestErrorf("screenshot was generated for %s, but failed to download from URL: %s. Error: %v", res.URL, res.ScreenshotURL, err)
	}
	data, w, h, ext, err := imageutil.FitWithin(data, o.maxDimension)
	if err != nil {
		return requestErrorf("screenshot was generated for %s, but the image could not be decoded: %v", res.URL, err)
	}
	target, name := screenshotTarget(o.output, res.URL, ext, now())
	var path string
	if o.output != "" && !isDir(o.output) {
		path, err = app.WriteOutput(target, name, "."+ext, data)
	} else {
		// Generated names carry only host and second, so concurrent
		// workers on the same host collide; claim the file exclusively
		// and suffix "-N" instead of silently overwriting a sibling.
		path, err = writeUnique(o.output, name, "."+ext, data)
	}
	if err != nil {
		return requestErrorf("write screenshot: %v", err)
	}
	out.Path, out.Width, out.Height, out.Bytes = path, w, h, len(data)
	return nil
}

// emitScreenshot prints the summary line and the payload for one shot.
func (app *App) emitScreenshot(res *crawlbase.CrawlResult, out screenshotJSON, store bool) error {
	app.Summaryf("crawled %s original_status=%d cb_status=%d token=%s bytes=%d screenshot_url=%s%s",
		res.URL, res.OriginalStatus, res.CBStatus, res.TokenType, out.Bytes, res.ScreenshotURL, summaryTail(out.Path))
	if app.JSON {
		return app.WriteJSON(out)
	}
	var b strings.Builder
	if store {
		b.WriteString(StoredMetadata(res))
	}
	if out.Path != "" {
		fmt.Fprintf(&b, "Screenshot saved: %s (%dx%d, %d bytes)\n", out.Path, out.Width, out.Height, out.Bytes)
	}
	fmt.Fprintf(&b, "Screenshot URL: %s (expires in ~1h)\n", res.ScreenshotURL)
	if res.ScreenshotRID != "" {
		fmt.Fprintf(&b, "Screenshot RID: %s (kept in the JS token's storage; remove with: crawlclimb storage delete --js %s)\n", res.ScreenshotRID, res.ScreenshotRID)
	}
	_, err := io.WriteString(app.Stdout, b.String())
	return err
}

// screenshotTarget decides where a screenshot lands: an explicit file
// (output is a file path), a generated name inside output (a directory),
// or the generated name in the current directory. It returns the path to
// pass to WriteOutput and the base name used when that path is a directory.
func screenshotTarget(output, pageURL, ext string, ts time.Time) (target, name string) {
	name = screenshotName(pageURL, ts)
	if output == "" {
		return name + "." + ext, name
	}
	if isDir(output) {
		return output, name
	}
	return output, filepath.Base(output)
}

// writeUnique writes data to <dir>/<name><ext>, or <name>-2<ext>, -3, …
// when that path already exists, creating the file with O_EXCL so two
// workers never claim the same name. dir "" means the current directory.
// It returns the absolute path written.
func writeUnique(dir, name, ext string, data []byte) (string, error) {
	if dir == "" {
		dir = "."
	}
	for i := 1; ; i++ {
		candidate := name + ext
		if i > 1 {
			candidate = fmt.Sprintf("%s-%d%s", name, i, ext)
		}
		target := filepath.Join(dir, candidate)
		f, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, werr := f.Write(data)
		cerr := f.Close()
		if werr != nil {
			return "", werr
		}
		if cerr != nil {
			return "", cerr
		}
		abs, err := filepath.Abs(target)
		if err != nil {
			abs = target
		}
		return abs, nil
	}
}

// screenshotName builds "screenshot-<host>-<YYYYMMDD-HHMMSS>".
func screenshotName(pageURL string, ts time.Time) string {
	host := "page"
	if u, err := url.Parse(pageURL); err == nil && u.Host != "" {
		host = u.Host
	}
	return "screenshot-" + Slug(host) + "-" + ts.Format("20060102-150405")
}
