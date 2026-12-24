package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/henryrivera/crawlclimb/internal/crawlbase"
	"github.com/henryrivera/crawlclimb/internal/markdown"
)

// maxStorageRIDs mirrors the Crawlbase cap on rids per bulk request.
const maxStorageRIDs = 100

// maxStorageListLimit is the largest page size /storage/rids accepts.
const maxStorageListLimit = 1000

// storageExtractor converts stored HTML to Markdown. The extractor is
// stateless and safe for concurrent use, so one instance serves every
// storage subcommand.
var storageExtractor = markdown.New()

func newStorageCmd(app *App) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "storage",
		Short: "Read and prune Crawlbase Cloud Storage",
		Long: `Work with pages put into Crawlbase Cloud Storage by ` + "`crawl --store`" + ` or
` + "`markdown --store`" + `.

Storage is per token: an item stored under the JavaScript token is invisible
to normal-token lookups. When the crawl summary said token=js, pass --js to
every storage call. Every subcommand accepts --js and --json.

Examples:
  crawlclimb storage count
  crawlclimb storage list --limit 50
  crawlclimb storage get --rid 1234567890 --as markdown
  crawlclimb storage list --limit 50 --json | jq -r '.rids[]' | crawlclimb storage bulk-get -`,
		Args: cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			return usageErrorf("storage needs a subcommand: get, delete, list, count, bulk-get, bulk-delete")
		},
	}
	cmd.AddCommand(
		newStorageGetCmd(app),
		newStorageDeleteCmd(app),
		newStorageListCmd(app),
		newStorageCountCmd(app),
		newStorageBulkGetCmd(app),
		newStorageBulkDeleteCmd(app),
	)
	return cmd
}

// ---- get ----

func newStorageGetCmd(app *App) *cobra.Command {
	var (
		rid      string
		pageURL  string
		as       string
		out      string
		maxChars int
		useJS    bool
	)
	cmd := &cobra.Command{
		Use:   "get (--rid RID | --url URL)",
		Short: "Fetch one stored page by RID or URL",
		Long: `Fetch a single stored page. Exactly one of --rid or --url is required.

--as json (default) prints the whole stored record, --as html prints the
body, --as markdown renders it with a "_RID: … • stored_at: …_" header line
and truncates at --max-chars (0 = unlimited, markdown only). With --json the
record is emitted as one NDJSON line. Pass --js when the page was stored
under the JavaScript token, otherwise the lookup returns "Not found".

Examples:
  crawlclimb storage get --rid 1234567890 --as markdown
  crawlclimb storage get --url https://example.com --as html -o page.html
  crawlclimb storage get --rid 1234567890 --js --json
  crawlclimb storage get --rid 1234567890 --as markdown --max-chars 0`,
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			if (rid == "") == (pageURL == "") {
				return usageErrorf("exactly one of --rid or --url is required")
			}
			normalized, err := normalizeStorageAs(as, false)
			if err != nil {
				return err
			}
			if maxChars < 0 {
				return usageErrorf("--max-chars must be >= 0")
			}
			client, err := app.Client()
			if err != nil {
				return err
			}
			item, err := client.StorageGet(c.Context(), crawlbase.StorageGetParams{RID: rid, URL: pageURL, UseJS: useJS})
			if err != nil {
				return app.storageFail("storage_get", rid, pageURL, err)
			}
			return app.emitStorageItem(item, normalized, maxChars, out, rid)
		},
	}
	f := cmd.Flags()
	f.StringVar(&rid, "rid", "", "request ID of the stored page")
	f.StringVar(&pageURL, "url", "", "URL of the stored page")
	f.StringVar(&as, "as", "json", "output form: json|html|markdown")
	f.IntVar(&maxChars, "max-chars", DefaultMarkdownMaxChars, "truncate markdown at N characters (0 = unlimited)")
	f.StringVarP(&out, "output", "o", "", "write the payload to this file (or directory)")
	f.BoolVar(&useJS, "js", false, "read the JavaScript token's storage bucket")
	return cmd
}

// emitStorageItem renders one stored item in the requested form, to a file
// when out is set, as NDJSON with --json, or to stdout otherwise.
func (app *App) emitStorageItem(item *crawlbase.StorageItem, as string, maxChars int, out, fallbackRID string) error {
	rid := item.RID
	if rid == "" {
		rid = fallbackRID
	}
	switch as {
	case "html":
		if out != "" {
			return app.writeStorageFile(out, storageSubject(rid, item.URL), ".html", item.Body, rid, item.URL)
		}
		if app.JSON {
			return app.WriteJSON(storageHTMLJSON{
				OK: true, RID: rid, URL: item.URL, StoredAt: item.StoredAt,
				OriginalStatus: item.OriginalStatus, CBStatus: item.CBStatus,
				HTML: item.Body, Bytes: len(item.Body),
			})
		}
		return app.writeText(item.Body)
	case "markdown":
		doc, res, truncated, err := renderStorageMarkdown(item, rid, maxChars)
		if err != nil {
			return err
		}
		if out != "" {
			return app.writeStorageFile(out, storageSubject(rid, item.URL), ".md", doc, rid, item.URL)
		}
		if app.JSON {
			return app.WriteJSON(storageMarkdownJSON{
				OK: true, RID: rid, URL: item.URL, StoredAt: item.StoredAt,
				Title: res.Title, Excerpt: res.Excerpt, Markdown: doc,
				Length: res.Length, Truncated: truncated,
			})
		}
		return app.writeText(doc)
	default: // json
		if app.JSON && out == "" {
			return app.WriteJSON(storageItemJSON{OK: true, StorageItem: *item})
		}
		payload, err := marshalStorageIndent(item)
		if err != nil {
			return err
		}
		if out != "" {
			return app.writeStorageFile(out, storageSubject(rid, item.URL), ".json", payload, rid, item.URL)
		}
		return app.writeText(payload)
	}
}

// ---- delete ----

func newStorageDeleteCmd(app *App) *cobra.Command {
	var useJS bool
	cmd := &cobra.Command{
		Use:   "delete <rid>",
		Short: "Delete one stored page",
		Long: `Delete a single stored page by request ID.

Text mode prints "Deleted <rid>"; --json emits {"ok":true,"rid":…,"response":…}
with the raw API answer. Storage is per token, so pass --js for items stored
under the JavaScript token.

Examples:
  crawlclimb storage delete 1234567890
  crawlclimb storage delete 1234567890 --js
  crawlclimb storage delete 1234567890 --json`,
		Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			rid := strings.TrimSpace(args[0])
			if rid == "" {
				return usageErrorf("rid must not be empty")
			}
			client, err := app.Client()
			if err != nil {
				return err
			}
			resp, err := client.StorageDelete(c.Context(), rid, useJS)
			if err != nil {
				return app.storageFail("storage_delete", rid, "", err)
			}
			if app.JSON {
				return app.WriteJSON(map[string]any{"ok": true, "rid": rid, "response": resp})
			}
			fmt.Fprintf(app.Stdout, "Deleted %s\n", rid)
			return nil
		},
	}
	cmd.Flags().BoolVar(&useJS, "js", false, "delete from the JavaScript token's storage bucket")
	return cmd
}

// ---- list ----

func newStorageListCmd(app *App) *cobra.Command {
	var (
		limit    int
		scroll   bool
		scrollID string
		order    string
		useJS    bool
	)
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List stored request IDs",
		Long: `List the RIDs held in Cloud Storage for the selected token.

Text mode prints a header line, then one RID per line, so the list pipes
straight into bulk-get or bulk-delete. --json emits
{"ok":true,"count":N,"rids":[…],"scroll_id":"…"}. Scroll sessions expire
after 15s of inactivity: issue the follow-up --scroll-id call immediately.

Examples:
  crawlclimb storage list --limit 20
  crawlclimb storage list --limit 100 --scroll
  crawlclimb storage list --scroll --scroll-id abc123 --order desc
  crawlclimb storage list --limit 50 --json | jq -r '.rids[]'`,
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			if err := validateListFlags(limit, order); err != nil {
				return err
			}
			client, err := app.Client()
			if err != nil {
				return err
			}
			res, err := client.StorageList(c.Context(), crawlbase.StorageListParams{
				Limit: limit, Scroll: scroll, ScrollID: scrollID, ScrollOrder: order, UseJS: useJS,
			})
			if err != nil {
				return app.storageFail("storage_list", "", "", err)
			}
			return app.writeStorageList(res)
		},
	}
	f := cmd.Flags()
	f.IntVar(&limit, "limit", 0, "page size, 1..1000 (0 = server default)")
	f.BoolVar(&scroll, "scroll", false, "open or continue a scroll session")
	f.StringVar(&scrollID, "scroll-id", "", "scroll session ID from a previous call")
	f.StringVar(&order, "order", "", "scroll order: asc|desc")
	f.BoolVar(&useJS, "js", false, "list the JavaScript token's storage bucket")
	return cmd
}

// validateListFlags checks --limit and --order before any request.
func validateListFlags(limit int, order string) error {
	if limit != 0 && (limit < 1 || limit > maxStorageListLimit) {
		return usageErrorf("--limit must be between 1 and %d", maxStorageListLimit)
	}
	if order != "" && order != "asc" && order != "desc" {
		return usageErrorf("--order must be asc or desc")
	}
	return nil
}

// writeStorageList prints one page of RIDs: a header line then one RID
// per line, or a single NDJSON object with --json.
func (app *App) writeStorageList(res *crawlbase.StorageListResult) error {
	rids := res.RIDs
	if rids == nil {
		rids = []string{}
	}
	if app.JSON {
		return app.WriteJSON(storageListJSON{OK: true, Count: len(rids), RIDs: rids, ScrollID: res.ScrollID})
	}
	var b strings.Builder
	if res.ScrollID != "" {
		fmt.Fprintf(&b, "Returned %d RID(s). More available: pass --scroll --scroll-id %s to continue (session expires after 15s of inactivity).\n", len(rids), res.ScrollID)
	} else {
		fmt.Fprintf(&b, "Returned %d RID(s). No more pages.\n", len(rids))
	}
	for _, r := range rids {
		b.WriteString(r + "\n")
	}
	_, err := io.WriteString(app.Stdout, b.String())
	return err
}

// ---- count ----

func newStorageCountCmd(app *App) *cobra.Command {
	var useJS bool
	cmd := &cobra.Command{
		Use:   "count",
		Short: "Print how many pages are stored",
		Long: `Print the number of documents in Cloud Storage for the selected token.

Text mode prints "Total: N"; --json emits {"ok":true,"total":N}. Counts are
per token, so run it twice (with and without --js) to see both buckets.

Examples:
  crawlclimb storage count
  crawlclimb storage count --js
  crawlclimb storage count --json | jq .total`,
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			client, err := app.Client()
			if err != nil {
				return err
			}
			total, err := client.StorageCount(c.Context(), useJS)
			if err != nil {
				return app.storageFail("storage_count", "", "", err)
			}
			if app.JSON {
				return app.WriteJSON(map[string]any{"ok": true, "total": total})
			}
			fmt.Fprintf(app.Stdout, "Total: %d\n", total)
			return nil
		},
	}
	cmd.Flags().BoolVar(&useJS, "js", false, "count the JavaScript token's storage bucket")
	return cmd
}

// ---- shared helpers ----

// storageItemJSON is the --json envelope for one stored record: ok plus the
// flattened item fields.
type storageItemJSON struct {
	OK bool `json:"ok"`
	crawlbase.StorageItem
}

type storageHTMLJSON struct {
	OK             bool   `json:"ok"`
	RID            string `json:"rid,omitempty"`
	URL            string `json:"url,omitempty"`
	StoredAt       string `json:"stored_at,omitempty"`
	OriginalStatus int    `json:"original_status,omitempty"`
	CBStatus       int    `json:"cb_status,omitempty"`
	HTML           string `json:"html"`
	Bytes          int    `json:"bytes"`
}

type storageMarkdownJSON struct {
	OK        bool   `json:"ok"`
	RID       string `json:"rid,omitempty"`
	URL       string `json:"url,omitempty"`
	StoredAt  string `json:"stored_at,omitempty"`
	Title     string `json:"title"`
	Excerpt   string `json:"excerpt,omitempty"`
	Markdown  string `json:"markdown"`
	Length    int    `json:"length"`
	Truncated bool   `json:"truncated"`
}

type storageMetaJSON struct {
	OK             bool   `json:"ok"`
	RID            string `json:"rid"`
	URL            string `json:"url"`
	StoredAt       string `json:"stored_at"`
	OriginalStatus int    `json:"original_status"`
	CBStatus       int    `json:"cb_status"`
	ByteLength     int    `json:"byte_length"`
}

type storageFileJSON struct {
	OK    bool   `json:"ok"`
	RID   string `json:"rid,omitempty"`
	URL   string `json:"url,omitempty"`
	Path  string `json:"path"`
	Bytes int    `json:"bytes"`
}

type storageListJSON struct {
	OK       bool     `json:"ok"`
	Count    int      `json:"count"`
	RIDs     []string `json:"rids"`
	ScrollID string   `json:"scroll_id,omitempty"`
}

// normalizeStorageAs validates --as and folds the MCP spelling
// "metadata_only" into "metadata".
func normalizeStorageAs(as string, bulk bool) (string, error) {
	valid := []string{"json", "html", "markdown"}
	if bulk {
		valid = append([]string{"metadata"}, valid...)
		if as == "metadata_only" {
			return "metadata", nil
		}
	}
	for _, v := range valid {
		if as == v {
			return as, nil
		}
	}
	return "", usageErrorf("--as must be one of %s", strings.Join(valid, ", "))
}

// renderStorageMarkdown converts a stored body to the markdown document
// "# Title\n\n_RID: … • stored_at: …_\n\n**Summary:** …\n\n<content>"
// (field order matches the MCP server's storage_get handler).
func renderStorageMarkdown(item *crawlbase.StorageItem, rid string, maxChars int) (string, *markdown.Result, bool, error) {
	res, err := storageExtractor.Extract(item.Body, item.URL)
	if err != nil {
		return "", nil, false, withCode(ExitRequest, fmt.Errorf("markdown conversion failed: %w", err))
	}
	content, truncated := markdown.Truncate(res.Content, maxChars)
	var b strings.Builder
	if res.Title != "" {
		b.WriteString("# " + res.Title + "\n\n")
	}
	fmt.Fprintf(&b, "_RID: %s • stored_at: %s_\n\n", rid, item.StoredAt)
	if res.Excerpt != "" {
		b.WriteString("**Summary:** " + res.Excerpt + "\n\n")
	}
	b.WriteString(content)
	return b.String(), res, truncated, nil
}

// marshalStorageIndent pretty-prints v with a 2-space indent.
func marshalStorageIndent(v any) (string, error) {
	buf, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return "", withCode(ExitRequest, fmt.Errorf("encode JSON: %w", err))
	}
	return string(buf), nil
}

// writeText writes a payload to stdout, guaranteeing a trailing newline.
func (app *App) writeText(s string) error {
	if s != "" && !strings.HasSuffix(s, "\n") {
		s += "\n"
	}
	_, err := io.WriteString(app.Stdout, s)
	return err
}

// writeStorageFile writes payload to out (a file, or a directory in which
// the name is derived from subject), reporting the path on stderr and, with
// --json, as one NDJSON line.
func (app *App) writeStorageFile(out, subject, ext, payload, rid, url string) error {
	path, err := app.WriteOutput(out, subject, ext, []byte(payload))
	if err != nil {
		return withCode(ExitRequest, err)
	}
	app.Summaryf("wrote %s bytes=%d", path, len(payload))
	if app.JSON {
		return app.WriteJSON(storageFileJSON{OK: true, RID: rid, URL: url, Path: path, Bytes: len(payload)})
	}
	return nil
}

// storageSubject picks the basis for a generated file name.
func storageSubject(rid, url string) string {
	if url != "" {
		return url
	}
	if rid != "" {
		return rid
	}
	return "storage"
}

// storageIsDir reports whether path is an existing directory.
func storageIsDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// storageFail renders a failed storage call: the --json error envelope on
// stdout, plus an error carrying the MCP-parity message
// "<op> failed (status N): <msg>" and the right exit code.
func (app *App) storageFail(op, rid, url string, err error) error {
	if app.JSON {
		_ = app.WriteJSON(ErrorJSON{OK: false, URL: url, RID: rid, Error: errorDetail(err)})
	}
	var apiErr *crawlbase.APIError
	if errors.As(err, &apiErr) {
		return withCode(ExitCode(err), fmt.Errorf("%s failed (status %d): %s", op, apiErr.Status, apiErr.Message))
	}
	return err
}
