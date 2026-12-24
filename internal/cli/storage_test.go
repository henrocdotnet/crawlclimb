package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henryrivera/crawlclimb/internal/crawlbase"
)

// decodeLines decodes NDJSON stdout into maps.
func decodeLines(t *testing.T, out string) []map[string]any {
	t.Helper()
	var got []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("decode %q: %v", line, err)
		}
		got = append(got, m)
	}
	return got
}

// ---- get ----

func TestStorageGetJSONText(t *testing.T) {
	h := newStorageHarness(t, "")
	item := sampleStorageItem("rid1", "https://example.com", "Example")
	h.fake.item = &item

	if code := h.run("storage", "get", "--rid", "rid1"); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	out := h.stdout.String()
	if !strings.HasPrefix(out, "{\n  \"rid\": \"rid1\"") {
		t.Fatalf("want pretty record with 2-space indent, got %q", out)
	}
	if !strings.Contains(out, "\"pc_status\": 200") {
		t.Errorf("record missing status fields: %s", out)
	}
	if len(h.fake.getParams) != 1 || h.fake.getParams[0].RID != "rid1" || h.fake.getParams[0].UseJS {
		t.Errorf("params = %+v", h.fake.getParams)
	}
}

func TestStorageGetJSONMode(t *testing.T) {
	h := newStorageHarness(t, "")
	item := sampleStorageItem("rid1", "https://example.com", "Example")
	h.fake.item = &item

	if code := h.run("--json", "storage", "get", "--url", "https://example.com", "--js"); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	lines := decodeLines(t, h.stdout.String())
	if len(lines) != 1 {
		t.Fatalf("want 1 NDJSON line, got %d", len(lines))
	}
	m := lines[0]
	if m["ok"] != true || m["rid"] != "rid1" || m["url"] != "https://example.com" {
		t.Errorf("envelope = %v", m)
	}
	if _, ok := m["body"]; !ok {
		t.Errorf("body missing from record: %v", m)
	}
	if !h.fake.getParams[0].UseJS {
		t.Errorf("--js did not reach the client: %+v", h.fake.getParams[0])
	}
}

func TestStorageGetHTML(t *testing.T) {
	h := newStorageHarness(t, "")
	item := sampleStorageItem("rid1", "https://example.com", "Example")
	h.fake.item = &item

	if code := h.run("storage", "get", "--rid", "rid1", "--as", "html"); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	if got := h.stdout.String(); got != item.Body+"\n" {
		t.Errorf("stdout = %q", got)
	}
}

func TestStorageGetMarkdown(t *testing.T) {
	h := newStorageHarness(t, "")
	item := sampleStorageItem("rid1", "https://example.com", "Example")
	h.fake.item = &item

	if code := h.run("storage", "get", "--rid", "rid1", "--as", "markdown"); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	out := h.stdout.String()
	if !strings.HasPrefix(out, "# Example\n\n_RID: rid1 • stored_at: 2026-09-12T10:00:00Z_\n\n") {
		t.Fatalf("header/meta order wrong: %q", out)
	}
	if !strings.Contains(out, "Hello from https://example.com") {
		t.Errorf("content missing: %q", out)
	}
}

func TestStorageGetMarkdownJSON(t *testing.T) {
	h := newStorageHarness(t, "")
	item := sampleStorageItem("rid1", "https://example.com", "Example")
	h.fake.item = &item

	if code := h.run("--json", "storage", "get", "--rid", "rid1", "--as", "markdown"); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	m := decodeLines(t, h.stdout.String())[0]
	if m["ok"] != true || m["title"] != "Example" || m["truncated"] != false {
		t.Errorf("envelope = %v", m)
	}
	if md, _ := m["markdown"].(string); !strings.Contains(md, "_RID: rid1 •") {
		t.Errorf("markdown = %q", md)
	}
}

func TestStorageGetMarkdownTruncates(t *testing.T) {
	h := newStorageHarness(t, "")
	item := sampleStorageItem("rid1", "https://example.com", "Example")
	h.fake.item = &item

	if code := h.run("--json", "storage", "get", "--rid", "rid1", "--as", "markdown", "--max-chars", "10"); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	m := decodeLines(t, h.stdout.String())[0]
	if m["truncated"] != true {
		t.Errorf("want truncated, got %v", m)
	}
	if md, _ := m["markdown"].(string); !strings.Contains(md, "[Content truncated: showing 10 of") {
		t.Errorf("markdown = %q", md)
	}
}

func TestStorageGetOutputFile(t *testing.T) {
	h := newStorageHarness(t, "")
	item := sampleStorageItem("rid1", "https://example.com", "Example")
	h.fake.item = &item
	path := filepath.Join(t.TempDir(), "page.html")

	if code := h.run("storage", "get", "--rid", "rid1", "--as", "html", "-o", path); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(data) != item.Body {
		t.Errorf("file = %q", data)
	}
	if h.stdout.String() != "" {
		t.Errorf("stdout must stay empty when -o is used, got %q", h.stdout.String())
	}
	if !strings.Contains(h.stderr.String(), "wrote "+path) {
		t.Errorf("stderr = %q", h.stderr.String())
	}
}

func TestStorageGetOutputFileJSON(t *testing.T) {
	h := newStorageHarness(t, "")
	item := sampleStorageItem("rid1", "https://example.com", "Example")
	h.fake.item = &item
	path := filepath.Join(t.TempDir(), "page.md")

	if code := h.run("--json", "storage", "get", "--rid", "rid1", "--as", "markdown", "-o", path); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	m := decodeLines(t, h.stdout.String())[0]
	if m["ok"] != true || m["path"] != path {
		t.Errorf("envelope = %v", m)
	}
}

func TestStorageGetUsageErrors(t *testing.T) {
	cases := [][]string{
		{"storage", "get"},
		{"storage", "get", "--rid", "r", "--url", "https://example.com"},
		{"storage", "get", "--rid", "r", "--as", "pdf"},
		{"storage", "get", "--rid", "r", "--max-chars", "-1"},
		{"storage", "get", "--rid", "r", "extra-arg"},
	}
	for _, args := range cases {
		h := newStorageHarness(t, "")
		item := sampleStorageItem("rid1", "https://example.com", "Example")
		h.fake.item = &item
		if code := h.run(args...); code != ExitUsage {
			t.Errorf("%v: exit = %d, want %d (stderr %s)", args, code, ExitUsage, h.stderr.String())
		}
	}
}

func TestStorageGetNotFound(t *testing.T) {
	h := newStorageHarness(t, "")
	h.fake.getErr = &crawlbase.APIError{Op: "storage_get", Message: "Not found in storage", Status: 404}

	if code := h.run("storage", "get", "--rid", "missing"); code != ExitRequest {
		t.Fatalf("exit = %d, want %d", code, ExitRequest)
	}
	if !strings.Contains(h.stderr.String(), "storage_get failed (status 404): Not found in storage") {
		t.Errorf("stderr = %q", h.stderr.String())
	}
	if h.stdout.String() != "" {
		t.Errorf("stdout = %q", h.stdout.String())
	}
}

func TestStorageGetNotFoundJSON(t *testing.T) {
	h := newStorageHarness(t, "")
	h.fake.getErr = &crawlbase.APIError{Op: "storage_get", Message: "Not found in storage", Status: 404}

	if code := h.run("--json", "storage", "get", "--rid", "missing"); code != ExitRequest {
		t.Fatalf("exit = %d, want %d", code, ExitRequest)
	}
	m := decodeLines(t, h.stdout.String())[0]
	if m["ok"] != false || m["rid"] != "missing" {
		t.Fatalf("envelope = %v", m)
	}
	detail, _ := m["error"].(map[string]any)
	if detail["message"] != "Not found in storage" || detail["status"] != float64(404) {
		t.Errorf("error detail = %v", detail)
	}
}

// ---- delete ----

func TestStorageDelete(t *testing.T) {
	h := newStorageHarness(t, "")
	h.fake.deleteResp = map[string]any{"rid": "rid1", "deleted": true}

	if code := h.run("storage", "delete", "rid1", "--js"); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	if got := h.stdout.String(); got != "Deleted rid1\n" {
		t.Errorf("stdout = %q", got)
	}
	if len(h.fake.deletedRIDs) != 1 || h.fake.deletedRIDs[0] != "rid1" || !h.fake.deleteJS[0] {
		t.Errorf("delete calls = %v / %v", h.fake.deletedRIDs, h.fake.deleteJS)
	}
}

func TestStorageDeleteJSON(t *testing.T) {
	h := newStorageHarness(t, "")
	h.fake.deleteResp = map[string]any{"deleted": true}

	if code := h.run("--json", "storage", "delete", "rid1"); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	m := decodeLines(t, h.stdout.String())[0]
	if m["ok"] != true || m["rid"] != "rid1" {
		t.Fatalf("envelope = %v", m)
	}
	resp, _ := m["response"].(map[string]any)
	if resp["deleted"] != true {
		t.Errorf("response = %v", resp)
	}
}

func TestStorageDeleteFailure(t *testing.T) {
	h := newStorageHarness(t, "")
	h.fake.deleteErr = &crawlbase.APIError{Op: "storage_delete", Message: "RID not found", Status: 200}

	if code := h.run("storage", "delete", "rid1"); code != ExitRequest {
		t.Fatalf("exit = %d, want %d", code, ExitRequest)
	}
	if !strings.Contains(h.stderr.String(), "storage_delete failed (status 200): RID not found") {
		t.Errorf("stderr = %q", h.stderr.String())
	}
}

func TestStorageDeleteArgCount(t *testing.T) {
	h := newStorageHarness(t, "")
	if code := h.run("storage", "delete"); code != ExitUsage {
		t.Errorf("exit = %d, want %d", code, ExitUsage)
	}
}

// ---- list ----

func TestStorageListText(t *testing.T) {
	h := newStorageHarness(t, "")
	h.fake.list = &crawlbase.StorageListResult{RIDs: []string{"a", "b"}}

	if code := h.run("storage", "list", "--limit", "2"); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	want := "Returned 2 RID(s). No more pages.\na\nb\n"
	if got := h.stdout.String(); got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
	if h.fake.listParams[0].Limit != 2 {
		t.Errorf("params = %+v", h.fake.listParams[0])
	}
}

func TestStorageListScrollHeader(t *testing.T) {
	h := newStorageHarness(t, "")
	h.fake.list = &crawlbase.StorageListResult{RIDs: []string{"a"}, ScrollID: "abc123"}

	if code := h.run("storage", "list", "--scroll", "--order", "desc", "--js"); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	want := "Returned 1 RID(s). More available: pass --scroll --scroll-id abc123 to continue (session expires after 15s of inactivity).\na\n"
	if got := h.stdout.String(); got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
	p := h.fake.listParams[0]
	if !p.Scroll || p.ScrollOrder != "desc" || !p.UseJS {
		t.Errorf("params = %+v", p)
	}
}

func TestStorageListJSON(t *testing.T) {
	h := newStorageHarness(t, "")
	h.fake.list = &crawlbase.StorageListResult{RIDs: []string{"a", "b"}, ScrollID: "s1"}

	if code := h.run("--json", "storage", "list", "--scroll-id", "s0"); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	m := decodeLines(t, h.stdout.String())[0]
	if m["ok"] != true || m["count"] != float64(2) || m["scroll_id"] != "s1" {
		t.Fatalf("envelope = %v", m)
	}
	rids, _ := m["rids"].([]any)
	if len(rids) != 2 || rids[0] != "a" {
		t.Errorf("rids = %v", rids)
	}
	if h.fake.listParams[0].ScrollID != "s0" {
		t.Errorf("scroll id not forwarded: %+v", h.fake.listParams[0])
	}
}

func TestStorageListEmptyJSON(t *testing.T) {
	h := newStorageHarness(t, "")
	h.fake.list = &crawlbase.StorageListResult{}

	if code := h.run("--json", "storage", "list"); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(h.stdout.String(), `"rids":[]`) {
		t.Errorf("want empty array, got %q", h.stdout.String())
	}
}

func TestStorageListUsageErrors(t *testing.T) {
	for _, args := range [][]string{
		{"storage", "list", "--limit", "0x"},
		{"storage", "list", "--limit", "1001"},
		{"storage", "list", "--limit", "-1"},
		{"storage", "list", "--order", "sideways"},
	} {
		h := newStorageHarness(t, "")
		h.fake.list = &crawlbase.StorageListResult{}
		if code := h.run(args...); code != ExitUsage {
			t.Errorf("%v: exit = %d, want %d", args, code, ExitUsage)
		}
	}
}

// ---- count ----

func TestStorageCount(t *testing.T) {
	h := newStorageHarness(t, "")
	h.fake.count = 42

	if code := h.run("storage", "count", "--js"); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	if got := h.stdout.String(); got != "Total: 42\n" {
		t.Errorf("stdout = %q", got)
	}
	if !h.fake.countJS[0] {
		t.Errorf("--js did not reach the client")
	}
}

func TestStorageCountJSON(t *testing.T) {
	h := newStorageHarness(t, "")
	h.fake.count = 7

	if code := h.run("--json", "storage", "count"); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	m := decodeLines(t, h.stdout.String())[0]
	if m["ok"] != true || m["total"] != float64(7) {
		t.Errorf("envelope = %v", m)
	}
}

// ---- bulk-get ----

func bulkItems() []crawlbase.StorageItem {
	return []crawlbase.StorageItem{
		sampleStorageItem("rid1", "https://example.com/a", "Alpha"),
		sampleStorageItem("rid2", "https://example.com/b", "Beta"),
	}
}

func TestStorageBulkGetMetadataText(t *testing.T) {
	h := newStorageHarness(t, "")
	h.fake.bulkItems = bulkItems()

	if code := h.run("storage", "bulk-get", "rid1", "rid2"); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	lines := strings.Split(strings.TrimRight(h.stdout.String(), "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("want header + 2 rows, got %q", h.stdout.String())
	}
	for _, col := range []string{"RID", "URL", "STORED_AT", "ORIG", "CB", "BYTES"} {
		if !strings.Contains(lines[0], col) {
			t.Errorf("header %q missing column %s", lines[0], col)
		}
	}
	if !strings.HasPrefix(lines[1], "rid1") || !strings.Contains(lines[1], "https://example.com/a") {
		t.Errorf("row = %q", lines[1])
	}
	if p := h.fake.bulkParams[0]; len(p.RIDs) != 2 || p.AutoDelete {
		t.Errorf("params = %+v", p)
	}
}

func TestStorageBulkGetMetadataJSON(t *testing.T) {
	h := newStorageHarness(t, "")
	h.fake.bulkItems = bulkItems()

	if code := h.run("--json", "storage", "bulk-get", "rid1", "rid2", "--auto-delete"); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	lines := decodeLines(t, h.stdout.String())
	if len(lines) != 2 {
		t.Fatalf("want 2 NDJSON lines, got %d", len(lines))
	}
	m := lines[0]
	if m["rid"] != "rid1" || m["cb_status"] != float64(200) || m["byte_length"] == float64(0) {
		t.Errorf("line = %v", m)
	}
	if _, ok := m["body"]; ok {
		t.Errorf("metadata must not carry the body: %v", m)
	}
	if !h.fake.bulkParams[0].AutoDelete {
		t.Errorf("--auto-delete did not reach the client")
	}
}

func TestStorageBulkGetMarkdownText(t *testing.T) {
	h := newStorageHarness(t, "")
	h.fake.bulkItems = bulkItems()

	if code := h.run("storage", "bulk-get", "rid1", "rid2", "--as", "markdown"); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	out := h.stdout.String()
	if !strings.HasPrefix(out, "## Alpha\n_RID: rid1 • stored_at: 2026-09-12T10:00:00Z_\n\n") {
		t.Fatalf("section head wrong: %q", out)
	}
	if !strings.Contains(out, "\n\n---\n\n## Beta\n") {
		t.Errorf("sections not separated by ---: %q", out)
	}
}

func TestStorageBulkGetMarkdownJSON(t *testing.T) {
	h := newStorageHarness(t, "")
	h.fake.bulkItems = bulkItems()

	if code := h.run("--json", "storage", "bulk-get", "rid1", "rid2", "--as", "markdown"); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	lines := decodeLines(t, h.stdout.String())
	if len(lines) != 2 || lines[1]["title"] != "Beta" || lines[1]["rid"] != "rid2" {
		t.Fatalf("lines = %v", lines)
	}
	if _, ok := lines[0]["markdown"].(string); !ok {
		t.Errorf("markdown field missing: %v", lines[0])
	}
}

func TestStorageBulkGetHTMLText(t *testing.T) {
	h := newStorageHarness(t, "")
	items := bulkItems()
	h.fake.bulkItems = items

	if code := h.run("storage", "bulk-get", "rid1", "rid2", "--as", "html"); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	out := h.stdout.String()
	if !strings.HasPrefix(out, "--- RID rid1 (https://example.com/a) ---\n"+items[0].Body) {
		t.Fatalf("html section wrong: %q", out)
	}
	if !strings.Contains(out, "\n\n--- RID rid2 (https://example.com/b) ---\n") {
		t.Errorf("second section missing: %q", out)
	}
}

func TestStorageBulkGetJSONForm(t *testing.T) {
	h := newStorageHarness(t, "")
	h.fake.bulkItems = bulkItems()

	if code := h.run("storage", "bulk-get", "rid1", "rid2", "--as", "json"); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	out := h.stdout.String()
	if !strings.HasPrefix(out, "[\n  {\n    \"rid\": \"rid1\"") {
		t.Errorf("want pretty array, got %q", out)
	}
	var arr []map[string]any
	if err := json.Unmarshal([]byte(out), &arr); err != nil {
		t.Fatalf("array does not parse: %v", err)
	}
	if len(arr) != 2 {
		t.Errorf("len = %d", len(arr))
	}
}

func TestStorageBulkGetRIDsFromStdinDash(t *testing.T) {
	h := newStorageHarness(t, "rid1\nrid2\n\nrid3\n")
	h.fake.bulkItems = bulkItems()

	if code := h.run("storage", "bulk-get", "-"); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	got := h.fake.bulkParams[0].RIDs
	if len(got) != 3 || got[2] != "rid3" {
		t.Errorf("rids = %v", got)
	}
}

func TestStorageBulkGetRIDsFromStdinNoArgs(t *testing.T) {
	h := newStorageHarness(t, "rid1 rid2\n")
	h.fake.bulkItems = bulkItems()

	if code := h.run("storage", "bulk-get"); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	if got := h.fake.bulkParams[0].RIDs; len(got) != 2 {
		t.Errorf("rids = %v", got)
	}
}

func TestStorageBulkGetNoRIDs(t *testing.T) {
	h := newStorageHarness(t, "")
	if code := h.run("storage", "bulk-get", "-"); code != ExitUsage {
		t.Errorf("empty stdin: exit = %d, want %d", code, ExitUsage)
	}
}

func TestStorageBulkGetTooManyRIDs(t *testing.T) {
	h := newStorageHarness(t, "")
	args := append([]string{"storage", "bulk-get"}, make([]string, 101)...)
	for i := 2; i < len(args); i++ {
		args[i] = "rid"
	}
	if code := h.run(args...); code != ExitUsage {
		t.Errorf("exit = %d, want %d (stderr %s)", code, ExitUsage, h.stderr.String())
	}
	if len(h.fake.bulkParams) != 0 {
		t.Errorf("client must not be called for an invalid rid list")
	}
}

func TestStorageBulkGetBadAs(t *testing.T) {
	h := newStorageHarness(t, "")
	if code := h.run("storage", "bulk-get", "rid1", "--as", "pdf"); code != ExitUsage {
		t.Errorf("exit = %d, want %d", code, ExitUsage)
	}
}

func TestStorageBulkGetMetadataOnlyAlias(t *testing.T) {
	h := newStorageHarness(t, "")
	h.fake.bulkItems = bulkItems()
	if code := h.run("storage", "bulk-get", "rid1", "--as", "metadata_only"); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	if !strings.Contains(h.stdout.String(), "BYTES") {
		t.Errorf("stdout = %q", h.stdout.String())
	}
}

func TestStorageBulkGetOutputFile(t *testing.T) {
	h := newStorageHarness(t, "")
	h.fake.bulkItems = bulkItems()
	path := filepath.Join(t.TempDir(), "all.md")

	if code := h.run("storage", "bulk-get", "rid1", "rid2", "--as", "markdown", "-o", path); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !strings.Contains(string(data), "## Alpha") || !strings.Contains(string(data), "## Beta") {
		t.Errorf("file = %q", data)
	}
	if h.stdout.String() != "" {
		t.Errorf("stdout = %q", h.stdout.String())
	}
}

func TestStorageBulkGetOutputDirectory(t *testing.T) {
	h := newStorageHarness(t, "")
	h.fake.bulkItems = bulkItems()
	dir := t.TempDir()

	if code := h.run("--json", "storage", "bulk-get", "rid1", "rid2", "--as", "html", "-o", dir); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("want 2 files, got %d", len(entries))
	}
	lines := decodeLines(t, h.stdout.String())
	if len(lines) != 2 || lines[0]["path"] == "" {
		t.Errorf("lines = %v", lines)
	}
}

func TestStorageBulkGetFailure(t *testing.T) {
	h := newStorageHarness(t, "")
	h.fake.bulkErr = &crawlbase.APIError{Op: "storage_bulk_get", Message: "boom", Status: 500}

	if code := h.run("storage", "bulk-get", "rid1"); code != ExitRequest {
		t.Fatalf("exit = %d, want %d", code, ExitRequest)
	}
	if !strings.Contains(h.stderr.String(), "storage_bulk_get failed (status 500): boom") {
		t.Errorf("stderr = %q", h.stderr.String())
	}
}

// ---- bulk-delete ----

func TestStorageBulkDeleteMixed(t *testing.T) {
	h := newStorageHarness(t, "")
	h.fake.bulkDel = []crawlbase.BulkDeleteResult{
		{RID: "a", Status: true},
		{RID: "b", Status: false, Result: "Not Found"},
		{RID: "c", Status: false, Result: "Internal error"},
	}

	code := h.run("storage", "bulk-delete", "a", "b", "c")
	if code != ExitRequest {
		t.Fatalf("exit = %d, want %d", code, ExitRequest)
	}
	want := "Deleted 1/3.\nNot Found (1): b\nFailed (1): c\n"
	if got := h.stdout.String(); got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
}

func TestStorageBulkDeleteNotFoundIsNotFailure(t *testing.T) {
	h := newStorageHarness(t, "")
	h.fake.bulkDel = []crawlbase.BulkDeleteResult{
		{RID: "a", Status: true},
		{RID: "b", Status: false, Result: "Not Found"},
	}

	if code := h.run("storage", "bulk-delete", "a", "b"); code != ExitOK {
		t.Fatalf("exit = %d, want %d", code, ExitOK)
	}
	if got := h.stdout.String(); got != "Deleted 1/2.\nNot Found (1): b\n" {
		t.Errorf("stdout = %q", got)
	}
}

func TestStorageBulkDeleteJSON(t *testing.T) {
	h := newStorageHarness(t, "")
	h.fake.bulkDel = []crawlbase.BulkDeleteResult{
		{RID: "a", Status: true},
		{RID: "b", Status: false, Result: "Not Found"},
		{RID: "c", Status: false, Result: "Internal error"},
	}

	if code := h.run("--json", "storage", "bulk-delete", "a", "b", "c"); code != ExitRequest {
		t.Fatalf("exit = %d, want %d", code, ExitRequest)
	}
	m := decodeLines(t, h.stdout.String())[0]
	if m["ok"] != false || m["total"] != float64(3) || m["deleted"] != float64(1) {
		t.Fatalf("envelope = %v", m)
	}
	nf, _ := m["not_found"].([]any)
	failed, _ := m["failed"].([]any)
	if len(nf) != 1 || nf[0] != "b" || len(failed) != 1 || failed[0] != "c" {
		t.Errorf("not_found = %v failed = %v", nf, failed)
	}
}

func TestStorageBulkDeleteAllOKJSON(t *testing.T) {
	h := newStorageHarness(t, "")
	h.fake.bulkDel = []crawlbase.BulkDeleteResult{{RID: "a", Status: true}}

	if code := h.run("--json", "storage", "bulk-delete", "a"); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	out := h.stdout.String()
	if !strings.Contains(out, `"ok":true`) || !strings.Contains(out, `"not_found":[]`) || !strings.Contains(out, `"failed":[]`) {
		t.Errorf("stdout = %q", out)
	}
}

func TestStorageBulkDeleteStdin(t *testing.T) {
	h := newStorageHarness(t, "a\nb\n")
	h.fake.bulkDel = []crawlbase.BulkDeleteResult{{RID: "a", Status: true}, {RID: "b", Status: true}}

	if code := h.run("storage", "bulk-delete", "-", "--js"); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	if got := h.fake.bulkDelRIDs[0]; len(got) != 2 || got[1] != "b" {
		t.Errorf("rids = %v", got)
	}
	if !h.fake.bulkDelJS[0] {
		t.Errorf("--js did not reach the client")
	}
}

// ---- parent command and help ----

func TestStorageWithoutSubcommand(t *testing.T) {
	h := newStorageHarness(t, "")
	if code := h.run("storage"); code != ExitUsage {
		t.Errorf("exit = %d, want %d", code, ExitUsage)
	}
}

func TestStorageHelpHasExamples(t *testing.T) {
	for _, sub := range []string{"get", "delete", "list", "count", "bulk-get", "bulk-delete"} {
		h := newStorageHarness(t, "")
		if code := h.run("storage", sub, "--help"); code != ExitOK {
			t.Fatalf("%s --help: exit = %d", sub, code)
		}
		out := h.stdout.String()
		if !strings.Contains(out, "Examples:") {
			t.Errorf("%s help has no examples", sub)
		}
		if !strings.Contains(out, "--js") {
			t.Errorf("%s help does not mention --js", sub)
		}
	}
}

// ---- client and API failures ----

// storageFailureCase is one failing storage invocation and its expected
// exit code and stderr fragment.
type storageFailureCase struct {
	name   string
	args   []string
	setup  func(h *storageHarness)
	code   int
	stderr string
}

func TestStorageListAndBulkDeleteFailures(t *testing.T) {
	apiErr := &crawlbase.APIError{Op: "x", Message: "upstream down", Status: 503}
	tooMany := append([]string{"storage", "bulk-delete"}, strings.Fields(strings.Repeat("r ", 101))...)
	for _, tc := range []storageFailureCase{
		{"list api", []string{"storage", "list"}, func(h *storageHarness) { h.fake.listErr = apiErr }, ExitRequest, "storage_list failed (status 503): upstream down"},
		{"list token", []string{"storage", "list"}, noTokenFactory, ExitConfig, "token"},
		{"bulk-delete api", []string{"storage", "bulk-delete", "a"}, func(h *storageHarness) { h.fake.bulkDelErr = apiErr }, ExitRequest, "storage_bulk_delete failed (status 503): upstream down"},
		{"bulk-delete token", []string{"storage", "bulk-delete", "a"}, noTokenFactory, ExitConfig, "token"},
		{"bulk-delete rids", tooMany, func(*storageHarness) {}, ExitUsage, "crawlclimb: error:"},
	} {
		checkStorageFailure(t, tc, false)
		checkStorageFailure(t, tc, true)
	}
}

// checkStorageFailure runs tc in text or --json mode: the exit code and
// stderr must match, text mode must leave stdout empty, and a --json
// request failure must emit one ok:false envelope.
func checkStorageFailure(t *testing.T, tc storageFailureCase, jsonMode bool) {
	t.Helper()
	h := newStorageHarness(t, "")
	tc.setup(h)
	args := tc.args
	if jsonMode {
		args = append([]string{"--json"}, args...)
	}
	if code := h.run(args...); code != tc.code {
		t.Errorf("%s json=%v: exit = %d, want %d (stderr %q)", tc.name, jsonMode, code, tc.code, h.stderr.String())
	}
	if !strings.Contains(h.stderr.String(), tc.stderr) {
		t.Errorf("%s json=%v: stderr = %q", tc.name, jsonMode, h.stderr.String())
	}
	switch {
	case !jsonMode && h.stdout.Len() != 0:
		t.Errorf("%s: stdout = %q", tc.name, h.stdout.String())
	case jsonMode && tc.code == ExitRequest:
		if m := decodeLines(t, h.stdout.String()); len(m) != 1 || m[0]["ok"] != false {
			t.Errorf("%s: envelope = %q", tc.name, h.stdout.String())
		}
	}
}

func noTokenFactory(h *storageHarness) {
	h.app.ClientFactory = func(*App) (Crawler, error) { return nil, crawlbase.ErrNoToken }
}

func TestStorageBulkDeleteJSONWriteError(t *testing.T) {
	h := newStorageHarness(t, "")
	h.fake.bulkDel = []crawlbase.BulkDeleteResult{{RID: "a", Status: true}}
	h.app.Stdout = errWriter{}
	if code := h.run("--json", "storage", "bulk-delete", "a"); code == ExitOK {
		t.Fatalf("a failed stdout write must not exit 0")
	}
	if !strings.Contains(h.stderr.String(), errBrokenPipe.Error()) {
		t.Errorf("stderr = %q", h.stderr.String())
	}
}

func TestStorageTextWriteErrors(t *testing.T) {
	for name, args := range map[string][]string{
		"list":        {"storage", "list"},
		"bulk-delete": {"storage", "bulk-delete", "a"},
	} {
		h := newStorageHarness(t, "")
		h.fake.list = &crawlbase.StorageListResult{RIDs: []string{"a"}}
		h.fake.bulkDel = []crawlbase.BulkDeleteResult{{RID: "a", Status: true}}
		h.app.Stdout = errWriter{}
		if code := h.run(args...); code == ExitOK {
			t.Errorf("%s: a failed stdout write must not exit 0", name)
		}
		if !strings.Contains(h.stderr.String(), errBrokenPipe.Error()) {
			t.Errorf("%s: stderr = %q", name, h.stderr.String())
		}
	}
}
