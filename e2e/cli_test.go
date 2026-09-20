package e2e

import (
	"encoding/json"
	"image/png"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// stubURL is a target the stub serves; no real network traffic occurs.
const stubURL = "https://target.test/page"

// jsonLines decodes NDJSON output into maps.
func jsonLines(t *testing.T, out string) []map[string]any {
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

func jsonLine(t *testing.T, out string) map[string]any {
	t.Helper()
	lines := jsonLines(t, out)
	if len(lines) != 1 {
		t.Fatalf("want one JSON line, got %d: %q", len(lines), out)
	}
	return lines[0]
}

func TestVersion(t *testing.T) {
	stdout, stderr, code := run(t, nil, "", "version")
	if code != 0 {
		t.Fatalf("exit = %d", code)
	}
	if !strings.HasPrefix(stdout, "crawlclimb ") {
		t.Errorf("stdout = %q", stdout)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}

	stdout, stderr, code = run(t, nil, "", "--json", "version")
	if code != 0 || stderr != "" {
		t.Fatalf("exit = %d, stderr = %q", code, stderr)
	}
	if m := jsonLine(t, stdout); m["ok"] != true || m["version"] == "" {
		t.Errorf("json = %v", m)
	}
}

func TestMarkdownText(t *testing.T) {
	s := newStub(t)
	stdout, stderr, code := run(t, s.env(), "", "markdown", stubURL)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %q", code, stderr)
	}
	if !strings.HasPrefix(stdout, "# Stub Page") {
		t.Errorf("stdout = %q", stdout)
	}
	if strings.Contains(stdout, "skip me") {
		t.Errorf("navigation was not stripped: %q", stdout)
	}
	if !strings.Contains(stderr, "crawlclimb: crawled "+stubURL+" original_status=200 cb_status=200 token=normal bytes=") {
		t.Errorf("stderr = %q", stderr)
	}
}

func TestMarkdownJSON(t *testing.T) {
	s := newStub(t)
	stdout, stderr, code := run(t, s.env(), "", "--json", "markdown", stubURL)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %q", code, stderr)
	}
	m := jsonLine(t, stdout)
	if m["ok"] != true || m["title"] != "Stub Page" || m["url"] != stubURL {
		t.Errorf("json = %v", m)
	}
	if md, _ := m["markdown"].(string); md == "" {
		t.Errorf("markdown empty: %v", m)
	}
}

func TestCrawlOutputFile(t *testing.T) {
	s := newStub(t)
	path := filepath.Join(t.TempDir(), "page.html")
	stdout, stderr, code := run(t, s.env(), "", "crawl", stubURL, "-o", path)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %q", code, stderr)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty when -o is used", stdout)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !strings.Contains(string(data), "<title>Stub Page</title>") {
		t.Errorf("file = %q", data)
	}
	if !strings.Contains(stderr, "saved="+path) {
		t.Errorf("stderr = %q", stderr)
	}
}

func TestCrawlStoreMetadata(t *testing.T) {
	s := newStub(t)
	stdout, stderr, code := run(t, s.env(), "", "crawl", "--store", stubURL)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %q", code, stderr)
	}
	if !strings.HasPrefix(stdout, "Stored "+stubURL+" in Crawlbase Cloud Storage\nRID: rid-") {
		t.Fatalf("stdout = %q", stdout)
	}
	for _, want := range []string{"Token: normal", "stored_at: ", "original_status: 200", "cb_status: 200", "storage_url: "} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout missing %q: %q", want, stdout)
		}
	}
	if strings.Contains(stdout, "<html>") {
		t.Errorf("body must not be printed with --store: %q", stdout)
	}
}

func TestMultiURLTextOrderAndFailure(t *testing.T) {
	s := newStub(t)
	a, bad, c := "https://target.test/a", "https://target.test/fail-hard", "https://target.test/c"
	stdout, stderr, code := run(t, s.env(), "", "crawl", "--concurrency", "3", a, bad, c)
	if code != 1 {
		t.Fatalf("exit = %d, want 1 (stderr %q)", code, stderr)
	}
	iA := strings.Index(stdout, "=== "+a+" ===")
	iBad := strings.Index(stdout, "=== "+bad+" === FAILED:")
	iC := strings.Index(stdout, "=== "+c+" ===")
	if iA < 0 || iBad < 0 || iC < 0 {
		t.Fatalf("missing section headers: %q", stdout)
	}
	if iA >= iBad || iBad >= iC {
		t.Errorf("sections out of input order: %d %d %d", iA, iBad, iC)
	}
	if !strings.Contains(stderr, "cb_status=599") {
		t.Errorf("stderr = %q", stderr)
	}
}

func TestMultiURLJSON(t *testing.T) {
	s := newStub(t)
	a, bad, c := "https://target.test/a", "https://target.test/fail-hard", "https://target.test/c"
	stdout, _, code := run(t, s.env(), "", "--json", "crawl", a, bad, c)
	if code != 1 {
		t.Fatalf("exit = %d, want 1", code)
	}
	lines := jsonLines(t, stdout)
	if len(lines) != 3 {
		t.Fatalf("want 3 NDJSON lines, got %d: %q", len(lines), stdout)
	}
	if lines[0]["ok"] != true || lines[1]["ok"] != false || lines[2]["ok"] != true {
		t.Errorf("ok flags = %v %v %v", lines[0]["ok"], lines[1]["ok"], lines[2]["ok"])
	}
	if lines[1]["url"] != bad {
		t.Errorf("failure line = %v", lines[1])
	}
}

func TestScreenshot(t *testing.T) {
	s := newStub(t)
	path := filepath.Join(t.TempDir(), "shot.png")
	stdout, stderr, code := run(t, s.env(), "", "screenshot", stubURL, "-o", path)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %q", code, stderr)
	}
	if !strings.Contains(stdout, "Screenshot saved: "+path) || !strings.Contains(stdout, "Screenshot URL: ") {
		t.Errorf("stdout = %q", stdout)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer f.Close()
	cfg, err := png.DecodeConfig(f)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if cfg.Width != 20 || cfg.Height != 10 {
		t.Errorf("image = %dx%d", cfg.Width, cfg.Height)
	}
	if !strings.Contains(stderr, "token=js") {
		t.Errorf("screenshot must use the JS token: %q", stderr)
	}
}

func TestScreenshotWithoutJSToken(t *testing.T) {
	s := newStub(t)
	env := s.env()
	delete(env, "CRAWLBASE_JS_TOKEN")
	stdout, stderr, code := run(t, env, "", "screenshot", stubURL, "-o", filepath.Join(t.TempDir(), "shot.png"))
	if code != 3 {
		t.Fatalf("exit = %d, want 3", code)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
	if !strings.Contains(stderr, "CRAWLBASE_JS_TOKEN") {
		t.Errorf("stderr = %q", stderr)
	}
	if n := s.countCalls("/", nil); n != 0 {
		t.Errorf("%d crawl requests made without a token", n)
	}
}

func TestBadURLIsUsageError(t *testing.T) {
	s := newStub(t)
	stdout, stderr, code := run(t, s.env(), "", "markdown", "not-a-url")
	if code != 2 {
		t.Fatalf("exit = %d, want 2", code)
	}
	if stdout != "" {
		t.Errorf("stdout = %q", stdout)
	}
	if !strings.Contains(stderr, "invalid URL") {
		t.Errorf("stderr = %q", stderr)
	}
}

func TestRetryOnTransientCBStatus(t *testing.T) {
	s := newStub(t)
	target := "https://target.test/fail-520"
	stdout, stderr, code := run(t, s.env(), "", "crawl", target)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %q", code, stderr)
	}
	if !strings.Contains(stdout, "Stub Page") {
		t.Errorf("stdout = %q", stdout)
	}
	if n := s.countCalls("/", map[string]string{"url": target}); n != 2 {
		t.Errorf("crawl attempts = %d, want 2", n)
	}
}

func TestStorageRoundTrip(t *testing.T) {
	s := newStub(t)
	env := s.env()

	stdout, stderr, code := run(t, env, "", "--json", "crawl", "--store", stubURL)
	if code != 0 {
		t.Fatalf("store: exit = %d, stderr = %q", code, stderr)
	}
	rid, _ := jsonLine(t, stdout)["rid"].(string)
	if rid == "" {
		t.Fatalf("no rid in %q", stdout)
	}

	stdout, stderr, code = run(t, env, "", "storage", "get", "--rid", rid, "--as", "markdown")
	if code != 0 {
		t.Fatalf("get: exit = %d, stderr = %q", code, stderr)
	}
	if !strings.Contains(stdout, "# Stub Page") || !strings.Contains(stdout, "_RID: "+rid+" •") {
		t.Errorf("get stdout = %q", stdout)
	}

	stdout, stderr, code = run(t, env, "", "--json", "storage", "list")
	if code != 0 {
		t.Fatalf("list: exit = %d, stderr = %q", code, stderr)
	}
	m := jsonLine(t, stdout)
	rids, _ := m["rids"].([]any)
	if len(rids) != 1 || rids[0] != rid {
		t.Errorf("list = %v", m)
	}

	stdout, stderr, code = run(t, env, rid+"\n", "storage", "bulk-get", "-", "--as", "metadata")
	if code != 0 {
		t.Fatalf("bulk-get: exit = %d, stderr = %q", code, stderr)
	}
	if !strings.Contains(stdout, "BYTES") || !strings.Contains(stdout, rid) || !strings.Contains(stdout, stubURL) {
		t.Errorf("bulk-get stdout = %q", stdout)
	}

	stdout, stderr, code = run(t, env, "", "storage", "delete", rid)
	if code != 0 {
		t.Fatalf("delete: exit = %d, stderr = %q", code, stderr)
	}
	if stdout != "Deleted "+rid+"\n" {
		t.Errorf("delete stdout = %q", stdout)
	}

	stdout, stderr, code = run(t, env, "", "storage", "get", "--rid", rid)
	if code != 1 {
		t.Fatalf("get after delete: exit = %d, want 1", code)
	}
	if stdout != "" {
		t.Errorf("stdout = %q", stdout)
	}
	if !strings.Contains(stderr, "storage_get failed (status 404)") {
		t.Errorf("stderr = %q", stderr)
	}
}

func TestStorageTokenIsolation(t *testing.T) {
	s := newStub(t)
	env := s.env()

	stdout, stderr, code := run(t, env, "", "--json", "crawl", "--store", "--js", stubURL)
	if code != 0 {
		t.Fatalf("store: exit = %d, stderr = %q", code, stderr)
	}
	line := jsonLine(t, stdout)
	rid, _ := line["rid"].(string)
	if rid == "" || line["token_type"] != "js" {
		t.Fatalf("expected a JS-token store, got %v", line)
	}

	if _, _, code = run(t, env, "", "storage", "get", "--rid", rid); code != 1 {
		t.Errorf("normal-token lookup: exit = %d, want 1", code)
	}
	stdout, stderr, code = run(t, env, "", "storage", "get", "--rid", rid, "--js")
	if code != 0 {
		t.Fatalf("js lookup: exit = %d, stderr = %q", code, stderr)
	}
	if !strings.Contains(stdout, `"rid": "`+rid+`"`) {
		t.Errorf("stdout = %q", stdout)
	}

	stdout, _, code = run(t, env, "", "--json", "storage", "count", "--js")
	if code != 0 || jsonLine(t, stdout)["total"] != float64(1) {
		t.Errorf("js count = %q (exit %d)", stdout, code)
	}
	stdout, _, code = run(t, env, "", "--json", "storage", "count")
	if code != 0 || jsonLine(t, stdout)["total"] != float64(0) {
		t.Errorf("normal count = %q (exit %d)", stdout, code)
	}
}

func TestBulkDeleteTooManyRIDs(t *testing.T) {
	s := newStub(t)
	rids := make([]string, 101)
	for i := range rids {
		rids[i] = "rid-x"
	}
	stdout, stderr, code := run(t, s.env(), strings.Join(rids, "\n")+"\n", "storage", "bulk-delete", "-")
	if code != 2 {
		t.Fatalf("exit = %d, want 2", code)
	}
	if stdout != "" {
		t.Errorf("stdout = %q", stdout)
	}
	if !strings.Contains(stderr, "between 1 and 100") {
		t.Errorf("stderr = %q", stderr)
	}
	if n := s.countCalls("/storage/bulk_delete", nil); n != 0 {
		t.Errorf("%d bulk_delete requests made for an over-long list", n)
	}
}

func TestQuietSuppressesSummaryNotErrors(t *testing.T) {
	s := newStub(t)
	stdout, stderr, code := run(t, s.env(), "", "-q", "markdown", stubURL)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %q", code, stderr)
	}
	if stdout == "" {
		t.Errorf("stdout must still carry the payload")
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty with -q", stderr)
	}

	_, stderr, code = run(t, s.env(), "", "-q", "crawl", "https://target.test/fail-hard")
	if code != 1 {
		t.Fatalf("exit = %d, want 1", code)
	}
	if !strings.Contains(stderr, "crawlclimb: error:") {
		t.Errorf("-q must not suppress errors: %q", stderr)
	}
}

func TestInstallToExplicitDirAndShow(t *testing.T) {
	dir := t.TempDir()
	stdout, stderr, code := run(t, nil, "", "install", "global", "--dir", dir)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %q", code, stderr)
	}
	target := filepath.Join(dir, "crawlclimb", "SKILL.md")
	if stdout != "Installed skill to "+target+"\n" {
		t.Errorf("stdout = %q", stdout)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read: %v", err)
	}

	shown, stderr, code := run(t, nil, "", "skill", "show")
	if code != 0 {
		t.Fatalf("show: exit = %d, stderr = %q", code, stderr)
	}
	if shown != string(data) {
		t.Errorf("skill show differs from the installed file")
	}

	_, stderr, code = run(t, nil, "", "install", "global", "--dir", dir)
	if code != 1 {
		t.Errorf("second install: exit = %d, want 1", code)
	}
	if !strings.Contains(stderr, "--force") {
		t.Errorf("stderr = %q", stderr)
	}
}

func TestInstallGlobalDetectsAgentFromHome(t *testing.T) {
	// A home containing only ~/.claude detects exactly one agent, so the
	// install needs no flags and no prompt. An empty PATH keeps detection
	// to the marker directory: agents whose binary happens to be installed
	// on the developer's machine must not change the outcome.
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"HOME": home, "PATH": ""}

	stdout, stderr, code := run(t, env, "", "install", "global")
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %q", code, stderr)
	}
	target := filepath.Join(home, ".claude", "skills", "crawlclimb", "SKILL.md")
	if stdout != "Installed skill to "+target+"\n" {
		t.Errorf("stdout = %q", stdout)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !strings.HasPrefix(string(data), "---") || !strings.Contains(string(data), "name: crawlclimb") {
		t.Errorf("installed file does not look like the skill: %.60q", data)
	}

	stdout, stderr, code = run(t, env, "", "--json", "skill", "list")
	if code != 0 {
		t.Fatalf("skill list: exit = %d, stderr = %q", code, stderr)
	}
	lines := jsonLines(t, stdout)
	if len(lines) < 5 {
		t.Fatalf("want one line per known agent, got %d", len(lines))
	}
	seen := false
	for _, m := range lines {
		if m["agent"] != "claude" {
			continue
		}
		seen = true
		if m["detected"] != true || m["installed"] != true || m["scope"] != "global" {
			t.Errorf("claude line = %v", m)
		}
	}
	if !seen {
		t.Errorf("no claude line in %v", lines)
	}
}

func TestInstallLocalIntoProjectRoot(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".cursor"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"HOME": t.TempDir(), "PATH": ""}

	stdout, stderr, code := run(t, env, "", "--json", "install", "local", "--root", root)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %q", code, stderr)
	}
	lines := jsonLines(t, stdout)
	if len(lines) != 1 {
		t.Fatalf("want one target, got %d: %q", len(lines), stdout)
	}
	m := lines[0]
	if m["agent"] != "cursor" || m["scope"] != "local" {
		t.Fatalf("line = %v", m)
	}
	target := filepath.Join(root, ".cursor", "skills", "crawlclimb", "SKILL.md")
	if m["path"] != target {
		t.Errorf("path = %v, want %q", m["path"], target)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("not installed: %v", err)
	}

	// A second run without --force must refuse and exit 1.
	_, stderr, code = run(t, env, "", "install", "local", "--root", root)
	if code != 1 {
		t.Errorf("second install: exit = %d, want 1", code)
	}
	if !strings.Contains(stderr, "--force") {
		t.Errorf("stderr = %q", stderr)
	}
}

func TestTokenNeverLeaksOnTransportError(t *testing.T) {
	// A port nothing listens on: the request fails inside net/http, whose
	// error text embeds the full request URL (token included).
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := l.Addr().String()
	if err := l.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	env := map[string]string{
		"CRAWLBASE_TOKEN":    normalToken,
		"CRAWLBASE_JS_TOKEN": jsToken,
		"CRAWLBASE_BASE_URL": "http://" + addr,
	}
	stdout, stderr, code := run(t, env, "", "--retries", "0", "crawl", stubURL)
	if code != 1 {
		t.Fatalf("exit = %d, want 1 (stderr %q)", code, stderr)
	}
	if stdout != "" {
		t.Errorf("stdout = %q", stdout)
	}
	for _, secret := range []string{normalToken, jsToken} {
		if strings.Contains(stderr, secret) {
			t.Errorf("token leaked into stderr: %q", stderr)
		}
	}
	if !strings.Contains(stderr, "crawlclimb: error:") {
		t.Errorf("stderr = %q", stderr)
	}
}

func TestScreenshotRIDRoundTrip(t *testing.T) {
	s := newStub(t)
	dir := t.TempDir()

	stdout, stderr, code := run(t, s.env(), "", "--json", "screenshot", stubURL, "-o", filepath.Join(dir, "a.png"))
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %q", code, stderr)
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(stdout)), &obj); err != nil {
		t.Fatalf("stdout is not one JSON object: %v: %q", err, stdout)
	}
	rid, _ := obj["screenshot_rid"].(string)
	if rid == "" {
		t.Fatalf("screenshot_rid missing: %v", obj)
	}

	// Text mode names the same RID and the delete command.
	stdout, stderr, code = run(t, s.env(), "", "screenshot", stubURL, "-o", filepath.Join(dir, "b.png"))
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %q", code, stderr)
	}
	if !strings.Contains(stdout, "Screenshot RID: ") || !strings.Contains(stdout, "crawlclimb storage delete --js ") {
		t.Errorf("text output lacks the RID line: %q", stdout)
	}

	// The image is invisible to the normal token's bucket.
	if _, _, code = run(t, s.env(), "", "storage", "get", "--rid", rid); code != 1 {
		t.Errorf("normal-token get exit = %d, want 1", code)
	}
	// Visible under --js, deletable, then gone.
	if _, stderr, code = run(t, s.env(), "", "storage", "get", "--rid", rid, "--js"); code != 0 {
		t.Fatalf("js get exit = %d, stderr = %q", code, stderr)
	}
	stdout, stderr, code = run(t, s.env(), "", "storage", "delete", "--js", rid)
	if code != 0 || strings.TrimSpace(stdout) != "Deleted "+rid {
		t.Fatalf("delete exit = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	if _, _, code = run(t, s.env(), "", "storage", "get", "--rid", rid, "--js"); code != 1 {
		t.Errorf("get after delete exit = %d, want 1", code)
	}
	if s.countCalls("/storage", map[string]string{"rid": rid, "token": jsToken}) < 3 {
		t.Errorf("expected js-bucket storage calls for %s, got %v", rid, s.calls())
	}
}
