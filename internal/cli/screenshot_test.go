package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henryrivera/crawlclimb/internal/crawlbase"
)

// imageServer serves a w×h PNG at /shot.png and 404 elsewhere.
func imageServer(t *testing.T, w, h int) *httptest.Server {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/shot.png" {
			http.NotFound(rw, r)
			return
		}
		rw.Header().Set("Content-Type", "image/png")
		_, _ = rw.Write(buf.Bytes())
	}))
	t.Cleanup(srv.Close)
	return srv
}

// screenshotHarness wires the fake to return srv's image URL and freezes
// the clock so default file names are predictable.
func screenshotHarness(t *testing.T, shotURL string) *harness {
	t.Helper()
	h := newHarness(t)
	h.fake.crawl = func(_ context.Context, p crawlbase.CrawlParams) (*crawlbase.CrawlResult, error) {
		r := okResult(p)
		r.ScreenshotURL = shotURL
		r.ScreenshotRID = "shot-rid-1"
		return r, nil
	}
	prev := now
	now = func() time.Time { return time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { now = prev })
	return h
}

func TestScreenshotDefaultFile(t *testing.T) {
	srv := imageServer(t, 100, 60)
	h := screenshotHarness(t, srv.URL+"/shot.png")
	dir := t.TempDir()
	t.Chdir(dir)

	if code := h.run("screenshot", "https://example.com/page"); code != ExitOK {
		t.Fatalf("exit %d, stderr: %s", code, h.stderr.String())
	}
	wantPath, _ := filepath.Abs(filepath.Join(dir, "screenshot-example.com-20260912-100000.png"))
	info, err := os.Stat(wantPath)
	if err != nil {
		t.Fatalf("file missing: %v", err)
	}
	out := h.stdout.String()
	wantOut := "Screenshot saved: " + wantPath + " (100x60, " + itoa(int(info.Size())) + " bytes)\n" +
		"Screenshot URL: " + srv.URL + "/shot.png (expires in ~1h)\n" +
		"Screenshot RID: shot-rid-1 (kept in the JS token's storage; remove with: crawlclimb storage delete --js shot-rid-1)\n"
	if out != wantOut {
		t.Errorf("stdout:\n%q\nwant:\n%q", out, wantOut)
	}
	p := h.fake.Calls()[0]
	if !p.Screenshot || !p.ForceJS {
		t.Errorf("screenshot must force Screenshot+ForceJS: %+v", p)
	}
	if !strings.Contains(h.stderr.String(), "token=js") || !strings.Contains(h.stderr.String(), " saved="+wantPath) {
		t.Errorf("summary: %q", h.stderr.String())
	}
}

func TestScreenshotResizeAndJSON(t *testing.T) {
	srv := imageServer(t, 200, 50)
	h := screenshotHarness(t, srv.URL+"/shot.png")
	file := filepath.Join(t.TempDir(), "hero.png")

	code := h.run("--json", "screenshot", "--max-dimension", "100", "-o", file,
		"--mode", "viewport", "--width", "1280", "--height", "800", "--page-wait", "500", "--device", "mobile", "--store",
		"https://example.com")
	if code != ExitOK {
		t.Fatalf("exit %d, stderr: %s", code, h.stderr.String())
	}
	var obj map[string]any
	if err := json.Unmarshal(h.stdout.Bytes(), &obj); err != nil {
		t.Fatalf("%v: %s", err, h.stdout.String())
	}
	// -o names the file explicitly, so the extension is kept as given even
	// though the payload was re-encoded as JPEG.
	if obj["path"] != file || obj["width"].(float64) != 100 || obj["height"].(float64) != 25 {
		t.Errorf("unexpected object: %v", obj)
	}
	if obj["screenshot_url"] != srv.URL+"/shot.png" || obj["rid"] != "rid-example.com" || obj["token_type"] != "js" {
		t.Errorf("fields missing: %v", obj)
	}
	if obj["screenshot_rid"] != "shot-rid-1" {
		t.Errorf("screenshot_rid missing: %v", obj)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if int(obj["bytes"].(float64)) != len(data) {
		t.Errorf("bytes=%v want %d", obj["bytes"], len(data))
	}
	if _, err := jpeg.Decode(bytes.NewReader(data)); err != nil {
		t.Errorf("resized output should be JPEG: %v", err)
	}
	p := h.fake.Calls()[0]
	if p.Mode != "viewport" || *p.Width != 1280 || *p.Height != 800 || *p.PageWait != 500 || p.Device != "mobile" || !p.Store {
		t.Errorf("params: %+v", p)
	}
}

func TestScreenshotStoreText(t *testing.T) {
	srv := imageServer(t, 10, 10)
	h := screenshotHarness(t, srv.URL+"/shot.png")
	file := filepath.Join(t.TempDir(), "s.png")
	if code := h.run("screenshot", "--store", "-o", file, "https://example.com"); code != ExitOK {
		t.Fatalf("exit %d", code)
	}
	out := h.stdout.String()
	if !strings.HasPrefix(out, "Stored https://example.com in Crawlbase Cloud Storage\nRID: rid-example.com\nToken: js\n") {
		t.Errorf("metadata block should come first: %q", out)
	}
	if !strings.Contains(out, "Screenshot saved: "+file+" (10x10, ") {
		t.Errorf("saved line missing: %q", out)
	}
}

func TestScreenshotURLOnly(t *testing.T) {
	h := screenshotHarness(t, "https://shots.example/abc.jpg")
	t.Chdir(t.TempDir())
	if code := h.run("screenshot", "--url-only", "https://example.com"); code != ExitOK {
		t.Fatalf("exit %d, stderr: %s", code, h.stderr.String())
	}
	if h.stdout.String() != "Screenshot URL: https://shots.example/abc.jpg (expires in ~1h)\n"+
		"Screenshot RID: shot-rid-1 (kept in the JS token's storage; remove with: crawlclimb storage delete --js shot-rid-1)\n" {
		t.Errorf("stdout: %q", h.stdout.String())
	}
	if entries, _ := os.ReadDir("."); len(entries) != 0 {
		t.Error("no file must be written with --url-only")
	}

	h = screenshotHarness(t, "https://shots.example/abc.jpg")
	if code := h.run("--json", "screenshot", "--url-only", "https://example.com"); code != ExitOK {
		t.Fatalf("exit %d", code)
	}
	var obj map[string]any
	if err := json.Unmarshal(h.stdout.Bytes(), &obj); err != nil {
		t.Fatal(err)
	}
	if obj["screenshot_url"] != "https://shots.example/abc.jpg" {
		t.Errorf("screenshot_url missing: %v", obj)
	}
	for _, absent := range []string{"path", "width", "height", "bytes"} {
		if _, ok := obj[absent]; ok {
			t.Errorf("%s must be omitted with --url-only", absent)
		}
	}
}

func TestScreenshotMultiURLDirectory(t *testing.T) {
	srv := imageServer(t, 8, 8)
	h := screenshotHarness(t, srv.URL+"/shot.png")
	dir := t.TempDir()
	if code := h.run("screenshot", "-o", dir, "https://a.com", "https://b.org/x"); code != ExitOK {
		t.Fatalf("exit %d, stderr: %s", code, h.stderr.String())
	}
	for _, name := range []string{"screenshot-a.com-20260912-100000.png", "screenshot-b.org-20260912-100000.png"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("expected %s: %v", name, err)
		}
	}
	out := h.stdout.String()
	if !strings.HasPrefix(out, "=== https://a.com ===\nScreenshot saved: ") || !strings.Contains(out, "=== https://b.org/x ===\nScreenshot saved: ") {
		t.Errorf("stdout: %q", out)
	}
}

func TestScreenshotMissingJSToken(t *testing.T) {
	h := screenshotHarness(t, "https://shots.example/abc.jpg")
	t.Setenv("CRAWLBASE_JS_TOKEN", "")
	if code := h.run("screenshot", "https://example.com"); code != ExitConfig {
		t.Fatalf("exit %d want %d", code, ExitConfig)
	}
	if len(h.fake.Calls()) != 0 {
		t.Error("no request must be made")
	}
	if !strings.Contains(h.stderr.String(), "JavaScript token (CRAWLBASE_JS_TOKEN) is required for screenshots") {
		t.Errorf("stderr: %q", h.stderr.String())
	}
	// A JS token alone is enough (normal token not needed).
	h = screenshotHarness(t, "https://shots.example/abc.jpg")
	t.Setenv("CRAWLBASE_TOKEN", "")
	if code := h.run("screenshot", "--url-only", "https://example.com"); code != ExitOK {
		t.Errorf("exit %d", code)
	}
}

func TestScreenshotFailures(t *testing.T) {
	// No screenshot_url in the response.
	h := newHarness(t)
	if code := h.run("screenshot", "https://example.com"); code != ExitRequest {
		t.Errorf("no url: exit %d want %d", code, ExitRequest)
	}
	if !strings.Contains(h.stderr.String(), "no screenshot URL returned") {
		t.Errorf("stderr: %q", h.stderr.String())
	}

	// Download fails with 404.
	srv := imageServer(t, 8, 8)
	h = screenshotHarness(t, srv.URL+"/missing.png")
	if code := h.run("--json", "screenshot", "https://example.com"); code != ExitRequest {
		t.Errorf("404: exit %d want %d", code, ExitRequest)
	}
	var obj map[string]any
	if err := json.Unmarshal(h.stdout.Bytes(), &obj); err != nil {
		t.Fatal(err)
	}
	if obj["ok"] != false || !strings.Contains(obj["error"].(map[string]any)["message"].(string), "failed to download") {
		t.Errorf("envelope: %v", obj)
	}

	// Crawl itself fails.
	h = newHarness(t)
	h.fake.crawl = func(context.Context, crawlbase.CrawlParams) (*crawlbase.CrawlResult, error) {
		return nil, apiErr("boom", 520, 0)
	}
	if code := h.run("screenshot", "https://example.com"); code != ExitRequest {
		t.Errorf("api: exit %d", code)
	}

	// Usage errors.
	for _, args := range [][]string{
		{"screenshot", "--mode", "sideways", "https://example.com"},
		{"screenshot", "--max-dimension", "-1", "https://example.com"},
		{"screenshot", "--device", "x", "https://example.com"},
		{"screenshot", "bad"},
		{"screenshot"},
	} {
		h = screenshotHarness(t, "https://shots.example/abc.jpg")
		if code := h.run(args...); code != ExitUsage {
			t.Errorf("%v: exit %d want %d", args, code, ExitUsage)
		}
	}
}

func TestScreenshotName(t *testing.T) {
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if got := screenshotName("https://www.example.com:8080/a", ts); got != "screenshot-www.example.com_8080-20260102-030405" {
		t.Errorf("got %q", got)
	}
	if got := screenshotName("garbage", ts); got != "screenshot-page-20260102-030405" {
		t.Errorf("got %q", got)
	}
	dir := t.TempDir()
	if target, name := screenshotTarget(dir, "https://x.com", "jpg", ts); target != dir || name != "screenshot-x.com-20260102-030405" {
		t.Errorf("dir target: %q %q", target, name)
	}
	if target, _ := screenshotTarget("", "https://x.com", "jpg", ts); target != "screenshot-x.com-20260102-030405.jpg" {
		t.Errorf("default target: %q", target)
	}
	if target, _ := screenshotTarget("out.png", "https://x.com", "jpg", ts); target != "out.png" {
		t.Errorf("explicit target: %q", target)
	}
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func TestScreenshotSameHostSameSecondDoesNotOverwrite(t *testing.T) {
	srv := imageServer(t, 8, 8)
	h := screenshotHarness(t, srv.URL+"/shot.png")
	dir := t.TempDir()
	if code := h.run("screenshot", "-o", dir, "https://a.com/x", "https://a.com/y"); code != ExitOK {
		t.Fatalf("exit %d, stderr: %s", code, h.stderr.String())
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		names := []string{}
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("want 2 files, got %v", names)
	}
	var lines []map[string]any
	h2 := screenshotHarness(t, srv.URL+"/shot.png")
	dir2 := t.TempDir()
	if code := h2.run("--json", "screenshot", "-o", dir2, "https://a.com/x", "https://a.com/y"); code != ExitOK {
		t.Fatalf("exit %d, stderr: %s", code, h2.stderr.String())
	}
	for _, l := range strings.Split(strings.TrimSpace(h2.stdout.String()), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("bad NDJSON line %q: %v", l, err)
		}
		lines = append(lines, m)
	}
	if len(lines) != 2 || lines[0]["path"] == lines[1]["path"] {
		t.Errorf("paths must differ: %v", lines)
	}
}

func TestScreenshotRIDLine(t *testing.T) {
	srv := imageServer(t, 10, 10)
	h := screenshotHarness(t, srv.URL+"/shot.png")
	file := filepath.Join(t.TempDir(), "s.png")
	if code := h.run("screenshot", "-o", file, "https://example.com"); code != ExitOK {
		t.Fatalf("exit %d, stderr: %s", code, h.stderr.String())
	}
	want := "Screenshot RID: shot-rid-1 (kept in the JS token's storage; remove with: crawlclimb storage delete --js shot-rid-1)\n"
	if !strings.Contains(h.stdout.String(), want) {
		t.Errorf("RID line missing: %q", h.stdout.String())
	}

	// No RID in the URL: the line is omitted rather than printed empty.
	h = screenshotHarness(t, srv.URL+"/shot.png")
	h.fake.crawl = func(_ context.Context, p crawlbase.CrawlParams) (*crawlbase.CrawlResult, error) {
		r := okResult(p)
		r.ScreenshotURL = srv.URL + "/shot.png"
		return r, nil
	}
	if code := h.run("screenshot", "-o", filepath.Join(t.TempDir(), "t.png"), "https://example.com"); code != ExitOK {
		t.Fatalf("exit %d", code)
	}
	if strings.Contains(h.stdout.String(), "Screenshot RID:") {
		t.Errorf("RID line printed without a RID: %q", h.stdout.String())
	}
}

func TestScreenshotUndecodableImage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		rw.Header().Set("Content-Type", "image/png")
		_, _ = rw.Write([]byte("definitely not a png"))
	}))
	t.Cleanup(srv.Close)
	h := screenshotHarness(t, srv.URL+"/shot.png")
	h.app.Stdin = strings.NewReader("")
	dir := t.TempDir()
	if code := h.run("screenshot", "-o", dir, "https://example.com"); code != ExitRequest {
		t.Fatalf("exit %d, want %d", code, ExitRequest)
	}
	if !strings.Contains(h.stderr.String(), "the image could not be decoded") {
		t.Errorf("stderr = %q", h.stderr.String())
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("nothing should be written, got %v", entries)
	}
}

func TestScreenshotWriteError(t *testing.T) {
	srv := imageServer(t, 8, 8)
	for name, output := range map[string]string{
		"file":      blockedPath(t, "shot.png"),
		"generated": "",
	} {
		h := screenshotHarness(t, srv.URL+"/shot.png")
		if output == "" {
			// A generated name lands in the working directory; make that
			// directory read-only so the exclusive create fails.
			dir := t.TempDir()
			t.Chdir(dir)
			if err := os.Chmod(dir, 0o500); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
		}
		args := []string{"screenshot", "https://example.com"}
		if output != "" {
			args = append(args, "-o", output)
		}
		if code := h.run(args...); code != ExitRequest {
			t.Errorf("%s: exit %d, want %d", name, code, ExitRequest)
		}
		if !strings.Contains(h.stderr.String(), "write screenshot:") {
			t.Errorf("%s: stderr = %q", name, h.stderr.String())
		}
	}
}
