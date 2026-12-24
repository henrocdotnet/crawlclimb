package cli

import (
	"context"
	"io"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/henryrivera/crawlclimb/internal/crawlbase"
	"github.com/henryrivera/crawlclimb/internal/markdown"
)

// crawlJSON is the --json shape of one crawl result.
type crawlJSON struct {
	OK bool `json:"ok"`
	*crawlbase.CrawlResult
	BodyLength int    `json:"body_length"`
	Truncated  bool   `json:"truncated"`
	Path       string `json:"path,omitempty"`
}

func newCrawlCmd(app *App) *cobra.Command {
	var (
		f          crawlFlags
		ajaxWait   int
		pageWait   int
		screenshot bool
		maxChars   int
	)
	cmd := &cobra.Command{
		Use:   "crawl <url>...",
		Short: "Fetch raw HTML through Crawlbase",
		Long: `Fetch one or more URLs through the Crawlbase Crawling API and print the
raw HTML body. With --store the page goes to Cloud Storage and only a
metadata block (RID, token, stored_at, statuses) is printed.

Tokens: uses the normal token. --device, --ajax-wait, --page-wait,
--screenshot and --js switch to the JavaScript token (exit 3 if missing).
Storage is per token: remember the "token=" value in the summary line.

Examples:
  crawlclimb crawl https://example.com
  crawlclimb crawl https://example.com -o page.html
  crawlclimb crawl --device mobile --page-wait 3000 https://spa.example.com
  crawlclimb crawl --store --concurrency 8 https://a.com https://b.com

--json prints one object per URL (input order) with the crawl result
fields, ok, body_length and truncated; body is omitted when stored or
written to a file (then "path" is set). Several URLs with -o require an
existing directory; files are named <host_path>.html.`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, urls []string) error {
			if err := f.validate(); err != nil {
				return err
			}
			if err := prepareURLs(urls, f.output); err != nil {
				return err
			}
			base := crawlbase.CrawlParams{Screenshot: screenshot}
			f.apply(&base)
			if cmd.Flags().Changed("ajax-wait") {
				base.AjaxWait = &ajaxWait
			}
			if cmd.Flags().Changed("page-wait") {
				base.PageWait = &pageWait
			}
			if err := app.checkTokens(base); err != nil {
				return err
			}
			client, err := app.Client()
			if err != nil {
				return err
			}
			work := func(ctx context.Context, u string) BatchResult {
				p := base
				p.URL = u
				res, err := client.Crawl(ctx, p)
				if err != nil {
					return BatchResult{Err: err}
				}
				return app.crawlResult(res, f.store, f.output, maxChars)
			}
			return app.runURLs(cmd.Context(), urls, f.concurrency, work)
		},
	}
	f.bindCommon(cmd)
	f.bindUserAgentJS(cmd)
	fl := cmd.Flags()
	fl.StringVar(&f.country, "country", "", "geolocation country code, e.g. US")
	fl.IntVar(&ajaxWait, "ajax-wait", 0, "wait for AJAX in ms (needs JS token)")
	fl.IntVar(&pageWait, "page-wait", 0, "wait after load in ms (needs JS token)")
	fl.BoolVar(&screenshot, "screenshot", false, "also capture a screenshot; its URL lands in the summary and JSON (needs JS token)")
	fl.IntVar(&maxChars, "max-chars", 0, "truncate the body to N characters (0 = unlimited)")
	return cmd
}

// crawlOutput is what one successful crawl prints: the (possibly
// truncated) body and where it went.
type crawlOutput struct {
	body      string
	bodyLen   int // rune count before truncation
	truncated bool
	store     bool
	path      string // file the body was written to, "" for stdout
}

// crawlResult prepares the output for one successful crawl. File writes
// happen here (worker goroutine); printing happens in Emit (caller
// goroutine, input order).
func (app *App) crawlResult(res *crawlbase.CrawlResult, store bool, output string, maxChars int) BatchResult {
	out := crawlOutput{bodyLen: utf8.RuneCountInString(res.Body), store: store}
	out.body, out.truncated = markdown.Truncate(res.Body, maxChars)
	if !store && output != "" {
		p, err := app.WriteOutput(output, res.URL, ".html", []byte(out.body))
		if err != nil {
			return BatchResult{Err: requestErrorf("write output: %v", err)}
		}
		out.path = p
	}
	return BatchResult{Emit: func() error { return app.emitCrawl(res, out) }}
}

// emitCrawl prints the summary line and the payload for one crawl.
func (app *App) emitCrawl(res *crawlbase.CrawlResult, out crawlOutput) error {
	summary := "crawled %s original_status=%d cb_status=%d token=%s bytes=%d"
	args := []any{res.URL, res.OriginalStatus, res.CBStatus, res.TokenType, len(res.Body)}
	if res.ScreenshotURL != "" {
		summary += " screenshot_url=%s"
		args = append(args, res.ScreenshotURL)
	}
	app.Summaryf(summary+summaryTail(out.path), args...)

	switch {
	case app.JSON:
		cr := *res
		cr.Body = ""
		if !out.store && out.path == "" {
			cr.Body = out.body
		}
		return app.WriteJSON(crawlJSON{OK: true, CrawlResult: &cr, BodyLength: out.bodyLen, Truncated: out.truncated, Path: out.path})
	case out.store:
		_, err := io.WriteString(app.Stdout, StoredMetadata(res))
		return err
	case out.path != "":
		return nil
	}
	return app.writeText(out.body)
}
