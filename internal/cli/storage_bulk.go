package cli

import (
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/henryrivera/crawlclimb/internal/crawlbase"
	"github.com/henryrivera/crawlclimb/internal/markdown"
)

// ---- bulk-get ----

func newStorageBulkGetCmd(app *App) *cobra.Command {
	var (
		as         string
		out        string
		maxChars   int
		autoDelete bool
		useJS      bool
	)
	cmd := &cobra.Command{
		Use:   "bulk-get <rid>...",
		Short: "Fetch up to 100 stored pages at once",
		Long: `Fetch several stored pages in one request (1 to 100 RIDs).

RIDs come from the arguments, or from stdin (one per line) when the single
argument is "-", or when no arguments are given and stdin is a pipe.
--as metadata (default) prints an aligned table; json prints the full
records; markdown prints "## title" sections separated by "---"; html
prints "--- RID x (url) ---" sections.
--json emits one NDJSON object per item. --auto-delete removes the items
after a successful read. Pass --js for items stored under the JavaScript
token.

Examples:
  crawlclimb storage bulk-get RID1 RID2 RID3
  crawlclimb storage bulk-get RID1 RID2 --as markdown --max-chars 0
  crawlclimb storage list --limit 50 --json | jq -r '.rids[]' | crawlclimb storage bulk-get - --as markdown
  crawlclimb storage bulk-get RID1 RID2 --auto-delete --as html -o pages/`,
		RunE: func(c *cobra.Command, args []string) error {
			rids, err := app.storageRIDs(args)
			if err != nil {
				return err
			}
			normalized, err := normalizeStorageAs(as, true)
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
			items, err := client.StorageBulkGet(c.Context(), crawlbase.StorageBulkGetParams{
				RIDs: rids, AutoDelete: autoDelete, UseJS: useJS,
			})
			if err != nil {
				return app.storageFail("storage_bulk_get", "", "", err)
			}
			return app.emitStorageBulk(items, normalized, maxChars, out)
		},
	}
	f := cmd.Flags()
	f.StringVar(&as, "as", "metadata", "output form: metadata|json|html|markdown")
	f.IntVar(&maxChars, "max-chars", DefaultMarkdownMaxChars, "truncate each markdown document at N characters (0 = unlimited)")
	f.BoolVar(&autoDelete, "auto-delete", false, "delete the items after fetching them")
	f.StringVarP(&out, "output", "o", "", "write to this file, or one file per item when it is a directory")
	f.BoolVar(&useJS, "js", false, "read the JavaScript token's storage bucket")
	return cmd
}

// storageDoc is one rendered item: the per-item payload (used for file
// output), its text-mode section, and its NDJSON form.
type storageDoc struct {
	rid     string
	url     string
	ext     string
	content string
	section string
	jsonVal any
}

// emitStorageBulk renders a bulk-get response in the requested form.
func (app *App) emitStorageBulk(items []crawlbase.StorageItem, as string, maxChars int, out string) error {
	if as == "metadata" {
		return app.emitStorageBulkMetadata(items, out)
	}
	docs := make([]storageDoc, 0, len(items))
	for i := range items {
		doc, err := app.buildStorageDoc(&items[i], as, maxChars)
		if err != nil {
			return err
		}
		docs = append(docs, doc)
	}
	// A directory target gets one file per item; a plain path gets the whole
	// rendered document.
	if out != "" && storageIsDir(out) {
		for _, d := range docs {
			if err := app.writeStorageFile(out, storageSubject(d.rid, d.url), d.ext, d.content, d.rid, d.url); err != nil {
				return err
			}
		}
		return nil
	}
	payload, err := app.joinStorageDocs(items, docs, as)
	if err != nil {
		return err
	}
	if out != "" {
		return app.writeStorageFile(out, "storage-bulk", storageExt(as), payload, "", "")
	}
	if app.JSON {
		for _, d := range docs {
			if err := app.WriteJSON(d.jsonVal); err != nil {
				return err
			}
		}
		return nil
	}
	return app.writeText(payload)
}

// buildStorageDoc renders one item for the html, markdown or json forms.
func (app *App) buildStorageDoc(item *crawlbase.StorageItem, as string, maxChars int) (storageDoc, error) {
	doc := storageDoc{rid: item.RID, url: item.URL}
	switch as {
	case "html":
		doc.ext = ".html"
		doc.content = item.Body
		doc.section = fmt.Sprintf("--- RID %s (%s) ---\n%s", item.RID, item.URL, item.Body)
		doc.jsonVal = storageHTMLJSON{
			OK: true, RID: item.RID, URL: item.URL, StoredAt: item.StoredAt,
			OriginalStatus: item.OriginalStatus, CBStatus: item.CBStatus,
			HTML: item.Body, Bytes: len(item.Body),
		}
	case "markdown":
		res, err := storageExtractor.Extract(item.Body, item.URL)
		if err != nil {
			return doc, withCode(ExitRequest, fmt.Errorf("markdown conversion failed for rid %s: %w", item.RID, err))
		}
		content, truncated := markdown.Truncate(res.Content, maxChars)
		title := res.Title
		if title == "" {
			title = storageSubject(item.RID, item.URL)
		}
		section := fmt.Sprintf("## %s\n_RID: %s • stored_at: %s_\n\n%s", title, item.RID, item.StoredAt, content)
		doc.ext = ".md"
		doc.content = section
		doc.section = section
		doc.jsonVal = storageMarkdownJSON{
			OK: true, RID: item.RID, URL: item.URL, StoredAt: item.StoredAt,
			Title: res.Title, Excerpt: res.Excerpt, Markdown: content,
			Length: res.Length, Truncated: truncated,
		}
	default: // json
		payload, err := marshalStorageIndent(item)
		if err != nil {
			return doc, err
		}
		doc.ext = ".json"
		doc.content = payload
		doc.section = payload
		doc.jsonVal = storageItemJSON{OK: true, StorageItem: *item}
	}
	return doc, nil
}

// joinStorageDocs builds the text-mode payload for a whole bulk response.
func (app *App) joinStorageDocs(items []crawlbase.StorageItem, docs []storageDoc, as string) (string, error) {
	switch as {
	case "markdown":
		return joinStorageSections(docs, "\n\n---\n\n"), nil
	case "html":
		return joinStorageSections(docs, "\n\n"), nil
	default: // json: one pretty-printed array, not a concatenation
		return marshalStorageIndent(items)
	}
}

func joinStorageSections(docs []storageDoc, sep string) string {
	sections := make([]string, 0, len(docs))
	for _, d := range docs {
		sections = append(sections, d.section)
	}
	return strings.Join(sections, sep)
}

func storageExt(as string) string {
	switch as {
	case "html":
		return ".html"
	case "markdown":
		return ".md"
	default:
		return ".json"
	}
}

// emitStorageBulkMetadata prints the rid/url/stored_at/status/size summary.
func (app *App) emitStorageBulkMetadata(items []crawlbase.StorageItem, out string) error {
	if app.JSON && out == "" {
		for i := range items {
			it := &items[i]
			if err := app.WriteJSON(storageMetaJSON{
				OK: true, RID: it.RID, URL: it.URL, StoredAt: it.StoredAt,
				OriginalStatus: it.OriginalStatus, CBStatus: it.CBStatus,
				ByteLength: len(it.Body),
			}); err != nil {
				return err
			}
		}
		return nil
	}
	var b strings.Builder
	w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "RID\tURL\tSTORED_AT\tORIG\tCB\tBYTES")
	for i := range items {
		it := &items[i]
		fmt.Fprintf(w, "%s\t%s\t%s\t%d\t%d\t%d\n", it.RID, it.URL, it.StoredAt, it.OriginalStatus, it.CBStatus, len(it.Body))
	}
	if err := w.Flush(); err != nil {
		return withCode(ExitRequest, err)
	}
	if out != "" {
		return app.writeStorageFile(out, "storage-bulk", ".txt", b.String(), "", "")
	}
	return app.writeText(b.String())
}

// ---- bulk-delete ----

type storageBulkDeleteJSON struct {
	OK       bool     `json:"ok"`
	Total    int      `json:"total"`
	Deleted  int      `json:"deleted"`
	NotFound []string `json:"not_found"`
	Failed   []string `json:"failed"`
}

func newStorageBulkDeleteCmd(app *App) *cobra.Command {
	var useJS bool
	cmd := &cobra.Command{
		Use:   "bulk-delete <rid>...",
		Short: "Delete up to 100 stored pages at once",
		Long: `Delete several stored pages in one request (1 to 100 RIDs).

RIDs come from the arguments, or from stdin (one per line) when the single
argument is "-", or when no arguments are given and stdin is a pipe.
Text mode prints "Deleted d/t." plus "Not Found (n): …" and "Failed (n): …"
lines; --json emits {"ok":…,"total":…,"deleted":…,"not_found":[…],
"failed":[…]}. Missing RIDs are reported but do not fail the run; a real
delete failure exits 1.
Pass --js for items stored under the JavaScript token.

Examples:
  crawlclimb storage bulk-delete RID1 RID2 RID3
  crawlclimb storage list --limit 100 --json | jq -r '.rids[]' | crawlclimb storage bulk-delete -
  crawlclimb storage bulk-delete RID1 RID2 --js --json`,
		RunE: func(c *cobra.Command, args []string) error {
			rids, err := app.storageRIDs(args)
			if err != nil {
				return err
			}
			client, err := app.Client()
			if err != nil {
				return err
			}
			results, err := client.StorageBulkDelete(c.Context(), rids, useJS)
			if err != nil {
				return app.storageFail("storage_bulk_delete", "", "", err)
			}
			return app.writeBulkDelete(tallyBulkDelete(results))
		},
	}
	cmd.Flags().BoolVar(&useJS, "js", false, "delete from the JavaScript token's storage bucket")
	return cmd
}

// tallyBulkDelete sorts per-RID outcomes into deleted, not found (which
// does not fail the run) and failed.
func tallyBulkDelete(results []crawlbase.BulkDeleteResult) storageBulkDeleteJSON {
	out := storageBulkDeleteJSON{Total: len(results), NotFound: []string{}, Failed: []string{}}
	for _, r := range results {
		switch {
		case r.Status:
			out.Deleted++
		case strings.EqualFold(strings.TrimSpace(r.Result), "not found"):
			out.NotFound = append(out.NotFound, r.RID)
		default:
			out.Failed = append(out.Failed, r.RID)
		}
	}
	out.OK = len(out.Failed) == 0
	return out
}

// writeBulkDelete prints the tally and fails the run when any deletion
// really failed.
func (app *App) writeBulkDelete(t storageBulkDeleteJSON) error {
	if app.JSON {
		if err := app.WriteJSON(t); err != nil {
			return err
		}
	} else {
		var b strings.Builder
		fmt.Fprintf(&b, "Deleted %d/%d.\n", t.Deleted, t.Total)
		if len(t.NotFound) > 0 {
			fmt.Fprintf(&b, "Not Found (%d): %s\n", len(t.NotFound), strings.Join(t.NotFound, ", "))
		}
		if len(t.Failed) > 0 {
			fmt.Fprintf(&b, "Failed (%d): %s\n", len(t.Failed), strings.Join(t.Failed, ", "))
		}
		if _, err := io.WriteString(app.Stdout, b.String()); err != nil {
			return err
		}
	}
	if !t.OK {
		return requestErrorf("storage_bulk_delete: %d of %d deletions failed", len(t.Failed), t.Total)
	}
	return nil
}

// ---- rid sourcing ----

// storageRIDs collects RIDs from args, or from stdin when the only argument
// is "-" or no arguments were given and stdin is not a terminal. It enforces
// the 1..100 cap locally so the error is a usage error, not a round trip.
func (app *App) storageRIDs(args []string) ([]string, error) {
	var rids []string
	switch {
	case len(args) == 1 && args[0] == "-":
		lines, err := ReadLines(app.Stdin)
		if err != nil {
			return nil, usageErrorf("read RIDs from stdin: %v", err)
		}
		rids = lines
	case len(args) == 0:
		if !storageStdinPiped(app.Stdin) {
			return nil, usageErrorf("no RIDs given: pass them as arguments, or pipe them in one per line and use -")
		}
		lines, err := ReadLines(app.Stdin)
		if err != nil {
			return nil, usageErrorf("read RIDs from stdin: %v", err)
		}
		rids = lines
	default:
		rids = args
	}
	out := make([]string, 0, len(rids))
	for _, r := range rids {
		if r = strings.TrimSpace(r); r != "" {
			out = append(out, r)
		}
	}
	if len(out) < 1 || len(out) > maxStorageRIDs {
		return nil, usageErrorf("expected between 1 and %d RIDs, got %d", maxStorageRIDs, len(out))
	}
	return out, nil
}

// storageStdinPiped reports whether stdin carries data. A non-*os.File
// reader (tests, pipes wrapped by callers) is treated as readable.
func storageStdinPiped(r io.Reader) bool {
	if r == nil {
		return false
	}
	f, ok := r.(*os.File)
	if !ok {
		return true
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice == 0
}
