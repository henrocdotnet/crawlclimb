package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/henryrivera/crawlclimb/internal/crawlbase"
)

// WriteJSON encodes v as a single NDJSON line on stdout.
func (app *App) WriteJSON(v any) error {
	enc := json.NewEncoder(app.Stdout)
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

// ErrorJSON is the --json failure envelope.
type ErrorJSON struct {
	OK    bool        `json:"ok"`
	URL   string      `json:"url,omitempty"`
	RID   string      `json:"rid,omitempty"`
	Error ErrorDetail `json:"error"`
}

// ErrorDetail describes a failure in --json mode.
type ErrorDetail struct {
	Message        string `json:"message"`
	Op             string `json:"op,omitempty"`
	Status         int    `json:"status,omitempty"`
	CBStatus       int    `json:"cb_status,omitempty"`
	OriginalStatus int    `json:"original_status,omitempty"`
}

// errorDetail flattens an error into the JSON envelope shape.
func errorDetail(err error) ErrorDetail {
	d := ErrorDetail{Message: err.Error()}
	var apiErr *crawlbase.APIError
	if errors.As(err, &apiErr) {
		d.Message = apiErr.Message
		d.Op = apiErr.Op
		d.Status = apiErr.Status
		d.CBStatus = apiErr.CBStatus
		d.OriginalStatus = apiErr.OriginalStatus
	}
	return d
}

// ReportFailure emits a failure for one unit of work (a URL or RID): the
// stderr error line always, plus the JSON envelope on stdout in --json
// mode, or a "=== url === FAILED" marker in multi-item text mode.
func (app *App) ReportFailure(subject string, err error, multi bool) {
	if subject != "" {
		app.Errorf("%s: %v", subject, err)
	} else {
		app.Errorf("%v", err)
	}
	if app.JSON {
		_ = app.WriteJSON(ErrorJSON{OK: false, URL: subject, Error: errorDetail(err)})
		return
	}
	if multi {
		fmt.Fprintf(app.Stdout, "=== %s === FAILED: %v\n", subject, err)
	}
}

// SectionHeader prints the multi-item separator in text mode.
func (app *App) SectionHeader(subject string, multi bool) {
	if multi && !app.JSON {
		fmt.Fprintf(app.Stdout, "=== %s ===\n", subject)
	}
}

// StoredMetadata renders the store=true metadata block (parity with the
// MCP server's formatStoredMetadata).
func StoredMetadata(res *crawlbase.CrawlResult) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Stored %s in Crawlbase Cloud Storage\n", res.URL)
	if res.RID != "" {
		fmt.Fprintf(&b, "RID: %s\n", res.RID)
	}
	if res.TokenType != "" {
		fmt.Fprintf(&b, "Token: %s\n", res.TokenType)
	}
	if res.StoredAt != "" {
		fmt.Fprintf(&b, "stored_at: %s\n", res.StoredAt)
	}
	if res.OriginalStatus != 0 {
		fmt.Fprintf(&b, "original_status: %d\n", res.OriginalStatus)
	}
	if res.CBStatus != 0 {
		fmt.Fprintf(&b, "cb_status: %d\n", res.CBStatus)
	}
	if res.StorageURL != "" {
		fmt.Fprintf(&b, "storage_url: %s\n", res.StorageURL)
	}
	if res.RID == "" {
		b.WriteString("\nNote: no RID returned by Crawlbase. Use `crawlclimb storage list` to find the latest entry.\n")
	}
	return b.String()
}

// WriteOutput writes payload to path (or stdout when path is ""). When
// path is a directory, the file name is derived from subject via Slug.
func (app *App) WriteOutput(path, subject, ext string, payload []byte) (string, error) {
	if path == "" {
		_, err := app.Stdout.Write(payload)
		return "", err
	}
	target := path
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		target = filepath.Join(path, Slug(subject)+ext)
	}
	if err := os.WriteFile(target, payload, 0o644); err != nil {
		return "", err
	}
	abs, err := filepath.Abs(target)
	if err != nil {
		abs = target
	}
	return abs, nil
}

var slugRE = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

// Slug turns a URL (or arbitrary string) into a filesystem-safe name:
// "https://example.com/a/b?x=1" → "example.com_a_b".
func Slug(s string) string {
	if u, err := url.Parse(s); err == nil && u.Host != "" {
		s = u.Host + u.Path
	}
	s = strings.Trim(slugRE.ReplaceAllString(s, "_"), "_.")
	if len(s) > 120 {
		s = s[:120]
	}
	if s == "" {
		s = "output"
	}
	return s
}

// ReadLines reads whitespace-separated tokens from r (used for RIDs on stdin).
func ReadLines(r io.Reader) ([]string, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	return strings.Fields(string(data)), nil
}

// ValidateURL checks that raw is an absolute http(s) URL.
func ValidateURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return usageErrorf("invalid URL %q: must be absolute http(s)", raw)
	}
	return nil
}
