package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henryrivera/crawlclimb/internal/crawlbase"
)

func TestSlug(t *testing.T) {
	cases := map[string]string{
		"https://example.com/a/b?x=1":      "example.com_a_b",
		"https://example.com":              "example.com",
		"https://example.com/":             "example.com",
		"http://www.site.org/path/to/page": "www.site.org_path_to_page",
		"https://h.com/über/ä":             "h.com_ber",
		"plain text here":                  "plain_text_here",
		"":                                 "output",
		"///":                              "output",
		"https://" + strings.Repeat("a", 200) + ".com": strings.Repeat("a", 120),
	}
	for in, want := range cases {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q)=%q want %q", in, got, want)
		}
	}
}

func TestValidateURL(t *testing.T) {
	for _, ok := range []string{"https://example.com", "http://a.b/c?d=e", "https://127.0.0.1:8080/x"} {
		if err := ValidateURL(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "example.com", "ftp://x.com", "https://", "/relative", "ht tp://x"} {
		err := ValidateURL(bad)
		if err == nil || ExitCode(err) != ExitUsage {
			t.Errorf("%q: expected usage error, got %v", bad, err)
		}
	}
}

func TestStoredMetadata(t *testing.T) {
	full := &crawlbase.CrawlResult{
		URL: "https://e.com", RID: "r1", TokenType: crawlbase.TokenJS, StoredAt: "ts",
		OriginalStatus: 200, CBStatus: 200, StorageURL: "https://s/r1",
	}
	want := "Stored https://e.com in Crawlbase Cloud Storage\nRID: r1\nToken: js\nstored_at: ts\noriginal_status: 200\ncb_status: 200\nstorage_url: https://s/r1\n"
	if got := StoredMetadata(full); got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
	noRID := StoredMetadata(&crawlbase.CrawlResult{URL: "https://e.com", TokenType: crawlbase.TokenNormal})
	if !strings.Contains(noRID, "Note: no RID returned by Crawlbase") || strings.Contains(noRID, "RID:") {
		t.Errorf("missing note: %q", noRID)
	}
}

func TestWriteOutput(t *testing.T) {
	h := newHarness(t)
	// stdout
	if p, err := h.app.WriteOutput("", "x", ".html", []byte("hi")); err != nil || p != "" || h.stdout.String() != "hi" {
		t.Errorf("stdout write: %v %q %q", err, p, h.stdout.String())
	}
	// file
	dir := t.TempDir()
	file := filepath.Join(dir, "f.html")
	p, err := h.app.WriteOutput(file, "https://x.com", ".html", []byte("a"))
	if err != nil || p != file {
		t.Errorf("file write: %v %q", err, p)
	}
	// directory → slug name
	p, err = h.app.WriteOutput(dir, "https://x.com/p", ".md", []byte("b"))
	if err != nil || p != filepath.Join(dir, "x.com_p.md") {
		t.Errorf("dir write: %v %q", err, p)
	}
	if data, _ := os.ReadFile(p); string(data) != "b" {
		t.Errorf("content: %q", data)
	}
	// unwritable
	if _, err := h.app.WriteOutput(filepath.Join(dir, "missing", "f"), "x", "", nil); err == nil {
		t.Error("expected error for missing parent dir")
	}
}

func TestReportFailureShapes(t *testing.T) {
	h := newHarness(t)
	apiE := &crawlbase.APIError{Op: "crawl", Message: "denied", Status: 200, CBStatus: 403, OriginalStatus: 401}
	h.app.ReportFailure("https://x.com", apiE, true)
	if h.stdout.String() != "=== https://x.com === FAILED: crawlbase: crawl: denied (status=200, cb_status=403, original_status=401)\n" {
		t.Errorf("text marker: %q", h.stdout.String())
	}
	if !strings.HasPrefix(h.stderr.String(), "crawlclimb: error: https://x.com: crawlbase: crawl: denied") {
		t.Errorf("stderr: %q", h.stderr.String())
	}

	h = newHarness(t)
	h.app.ReportFailure("https://x.com", apiE, false)
	if h.stdout.Len() != 0 {
		t.Errorf("single-item text mode must not touch stdout: %q", h.stdout.String())
	}

	h = newHarness(t)
	h.app.JSON = true
	h.app.ReportFailure("https://x.com", apiE, true)
	var env ErrorJSON
	if err := json.Unmarshal(h.stdout.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.OK || env.URL != "https://x.com" || env.Error.Message != "denied" || env.Error.Op != "crawl" ||
		env.Error.Status != 200 || env.Error.CBStatus != 403 || env.Error.OriginalStatus != 401 {
		t.Errorf("envelope: %+v", env)
	}

	h = newHarness(t)
	h.app.JSON = true
	h.app.ReportFailure("", errors.New("plain"), false)
	if !strings.Contains(h.stdout.String(), `"message":"plain"`) || strings.Contains(h.stdout.String(), `"url"`) {
		t.Errorf("plain error envelope: %q", h.stdout.String())
	}
	if h.stderr.String() != "crawlclimb: error: plain\n" {
		t.Errorf("stderr: %q", h.stderr.String())
	}
}

func TestExitCodeMapping(t *testing.T) {
	cases := map[int]error{
		ExitOK:      nil,
		ExitConfig:  crawlbase.ErrJSTokenRequired,
		ExitUsage:   crawlbase.ErrInvalidParams,
		ExitRequest: &crawlbase.APIError{Message: "x"},
	}
	for want, err := range cases {
		if got := ExitCode(err); got != want {
			t.Errorf("ExitCode(%v)=%d want %d", err, got, want)
		}
	}
	if ExitCode(usageErrorf("u")) != ExitUsage || ExitCode(requestErrorf("r")) != ExitRequest || ExitCode(errors.New("?")) != ExitUsage {
		t.Error("helper errors map wrong")
	}
	if ExitCode(missingJSTokenError{}) != ExitConfig || !errors.Is(missingJSTokenError{}, crawlbase.ErrJSTokenRequired) {
		t.Error("missingJSTokenError must map to exit 3 and match the sentinel")
	}
}

func TestVersionCommand(t *testing.T) {
	h := newHarness(t)
	if code := h.run("version"); code != ExitOK || !strings.HasPrefix(h.stdout.String(), "crawlclimb test (go") {
		t.Errorf("exit %d out %q", code, h.stdout.String())
	}
	h = newHarness(t)
	if code := h.run("--json", "version"); code != ExitOK || !strings.Contains(h.stdout.String(), `"version":"test"`) {
		t.Errorf("exit %d out %q", code, h.stdout.String())
	}
}
