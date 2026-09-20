package cli

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/henryrivera/crawlclimb/internal/crawlbase"
	"github.com/henryrivera/crawlclimb/internal/markdown"
)

// markdownJSON is the --json shape of one markdown result.
type markdownJSON struct {
	OK             bool                `json:"ok"`
	URL            string              `json:"url"`
	Title          string              `json:"title,omitempty"`
	Excerpt        string              `json:"excerpt,omitempty"`
	Markdown       string              `json:"markdown,omitempty"`
	Length         int                 `json:"length,omitempty"`
	Truncated      bool                `json:"truncated"`
	OriginalStatus int                 `json:"original_status"`
	CBStatus       int                 `json:"cb_status"`
	TokenType      crawlbase.TokenType `json:"token_type"`
	FinalURL       string              `json:"final_url,omitempty"`
	RID            string              `json:"rid,omitempty"`
	StoredAt       string              `json:"stored_at,omitempty"`
	StorageURL     string              `json:"storage_url,omitempty"`
	Path           string              `json:"path,omitempty"`
}

func newMarkdownCmd(app *App) *cobra.Command {
	var (
		f        crawlFlags
		maxChars int
	)
	cmd := &cobra.Command{
		Use:   "markdown <url>...",
		Short: "Crawl a page and print clean Markdown",
		Long: `Fetch one or more URLs and convert the main content to Markdown:
"# Title", a "**Summary:**" line, then the body. Navigation, ads, scripts
and similar noise are stripped. Use this first when the goal is reading.

Tokens: uses the normal token. --device and --js switch to the
JavaScript token (exit 3 if missing). With --store the original HTML is
stored and only the metadata block is printed.

Examples:
  crawlclimb markdown https://example.com
  crawlclimb markdown --max-chars 0 -o article.md https://news.example.com/story
  crawlclimb markdown --device mobile https://spa.example.com
  crawlclimb markdown --json https://example.com | jq -r .title

Output is truncated at --max-chars characters (default 50000, 0 =
unlimited) with a "[Content truncated: ...]" marker. --json prints one
object per URL: ok, url, title, excerpt, markdown, length, truncated,
original_status, cb_status, token_type, rid, stored_at, storage_url, path.
Several URLs with -o require an existing directory; files are named
<host_path>.md.`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, urls []string) error {
			if err := f.validate(); err != nil {
				return err
			}
			if err := prepareURLs(urls, f.output); err != nil {
				return err
			}
			var base crawlbase.CrawlParams
			f.apply(&base)
			if err := app.checkTokens(base); err != nil {
				return err
			}
			client, err := app.Client()
			if err != nil {
				return err
			}
			ex := markdown.New()
			work := func(ctx context.Context, u string) BatchResult {
				p := base
				p.URL = u
				res, err := client.Crawl(ctx, p)
				if err != nil {
					return BatchResult{Err: err}
				}
				return app.markdownResult(ex, res, f.store, f.output, maxChars)
			}
			return app.runURLs(cmd.Context(), urls, f.concurrency, work)
		},
	}
	f.bindCommon(cmd)
	f.bindUserAgentJS(cmd)
	cmd.Flags().IntVar(&maxChars, "max-chars", DefaultMarkdownMaxChars, "truncate the markdown to N characters (0 = unlimited)")
	return cmd
}

// markdownResult converts one crawled page and prepares its output.
func (app *App) markdownResult(ex *markdown.Extractor, res *crawlbase.CrawlResult, store bool, output string, maxChars int) BatchResult {
	out := markdownJSON{
		OK:             true,
		URL:            res.URL,
		OriginalStatus: res.OriginalStatus,
		CBStatus:       res.CBStatus,
		TokenType:      res.TokenType,
		FinalURL:       res.FinalURL,
		RID:            res.RID,
		StoredAt:       res.StoredAt,
		StorageURL:     res.StorageURL,
	}

	var (
		doc       string
		truncated bool
		mdLen     int
	)
	if !store {
		md, err := ex.Extract(res.Body, res.URL)
		if err != nil {
			return BatchResult{Err: requestErrorf("%v", err)}
		}
		doc, truncated = markdown.Render(md, maxChars)
		out.Title = md.Title
		out.Excerpt = md.Excerpt
		out.Markdown, _ = markdown.Truncate(md.Content, maxChars)
		out.Length = md.Length
		out.Truncated = truncated
		mdLen = md.Length

		if output != "" {
			p, err := app.WriteOutput(output, res.URL, ".md", []byte(doc+"\n"))
			if err != nil {
				return BatchResult{Err: requestErrorf("write output: %v", err)}
			}
			out.Path = p
			out.Markdown = ""
		}
	}

	emit := func() error {
		app.Summaryf("crawled %s original_status=%d cb_status=%d token=%s bytes=%d markdown_chars=%d%s",
			res.URL, res.OriginalStatus, res.CBStatus, res.TokenType, len(res.Body), mdLen, summaryTail(out.Path))
		if app.JSON {
			return app.WriteJSON(out)
		}
		if store {
			_, err := app.Stdout.Write([]byte(StoredMetadata(res)))
			return err
		}
		if out.Path != "" {
			return nil
		}
		_, err := app.Stdout.Write([]byte(doc + "\n"))
		return err
	}
	return BatchResult{Emit: emit}
}
