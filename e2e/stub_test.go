package e2e

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// Tokens used by the stub-backed suite. They are fake; any appearance in
// output is a leak.
const (
	normalToken = "normal-test-token"
	jsToken     = "js-test-token"
)

// storedItem is one page in a stub storage bucket.
type storedItem struct {
	RID            string `json:"rid"`
	URL            string `json:"url"`
	StoredAt       string `json:"stored_at"`
	OriginalStatus int    `json:"original_status"`
	PCStatus       int    `json:"pc_status"`
	Body           string `json:"body"`
}

// stubRequest records one call for assertions.
type stubRequest struct {
	Method string
	Path   string
	Query  url.Values
}

// stub is an in-memory Crawlbase good enough for the CLI: one crawl
// endpoint, the storage endpoints, and a /shot route serving a PNG.
// Storage is keyed by the `token` query parameter, so the two buckets
// behave like the real per-token isolation.
type stub struct {
	srv *httptest.Server
	png []byte

	mu       sync.Mutex
	buckets  map[string]map[string]*storedItem
	order    map[string][]string // rid insertion order per token
	requests []stubRequest
	failures map[string]int // target URL → attempts seen
	seq      int
}

// newStub starts a stub server closed at the end of the test.
func newStub(t *testing.T) *stub {
	t.Helper()
	s := &stub{
		buckets:  map[string]map[string]*storedItem{},
		order:    map[string][]string{},
		failures: map[string]int{},
		png:      makePNG(t, 20, 10),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handle)
	s.srv = httptest.NewServer(mux)
	t.Cleanup(s.srv.Close)
	return s
}

// env returns the environment that points the CLI at this stub.
func (s *stub) env() map[string]string {
	return map[string]string{
		"CRAWLBASE_TOKEN":    normalToken,
		"CRAWLBASE_JS_TOKEN": jsToken,
		"CRAWLBASE_BASE_URL": s.srv.URL,
	}
}

// calls returns the recorded requests.
func (s *stub) calls() []stubRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]stubRequest(nil), s.requests...)
}

// countCalls counts recorded requests whose path matches and whose query
// contains every key/value in match ("" value matches any value).
func (s *stub) countCalls(path string, match map[string]string) int {
	n := 0
	for _, c := range s.calls() {
		if c.Path != path {
			continue
		}
		ok := true
		for k, v := range match {
			got := c.Query.Get(k)
			if got == "" || (v != "" && got != v) {
				ok = false
				break
			}
		}
		if ok {
			n++
		}
	}
	return n
}

func (s *stub) handle(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.requests = append(s.requests, stubRequest{Method: r.Method, Path: r.URL.Path, Query: r.URL.Query()})
	s.mu.Unlock()

	switch r.URL.Path {
	case "/":
		s.handleCrawl(w, r)
	case "/shot":
		// Mirrors the live API: the image is a storage item in the
		// JavaScript token's bucket, addressed by RID, so a normal-token
		// fetch or a deleted RID is a 404.
		q := r.URL.Query()
		s.mu.Lock()
		item := s.buckets[q.Get("token")][q.Get("rid")]
		s.mu.Unlock()
		if q.Get("token") != jsToken || item == nil {
			http.Error(w, "Not found in storage", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte(item.Body))
	case "/storage":
		s.handleStorage(w, r)
	case "/storage/rids":
		s.handleList(w, r)
	case "/storage/total_count":
		s.handleCount(w, r)
	case "/storage/bulk":
		s.handleBulkGet(w, r)
	case "/storage/bulk_delete":
		s.handleBulkDelete(w, r)
	default:
		http.Error(w, "no such stub route: "+r.URL.Path, http.StatusNotFound)
	}
}

// handleCrawl mimics the Crawling API. Two target-URL hooks drive the
// failure tests: "fail-520" answers cb_status 520 once (retryable) and
// then succeeds; "fail-hard" always answers a non-chargeable 599.
func (s *stub) handleCrawl(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	token, target := q.Get("token"), q.Get("url")

	switch {
	case strings.Contains(target, "fail-520"):
		s.mu.Lock()
		s.failures[target]++
		attempt := s.failures[target]
		s.mu.Unlock()
		if attempt == 1 {
			w.Header().Set("original_status", "200")
			w.Header().Set("pc_status", "520")
			w.Header().Set("url", target)
			_, _ = w.Write([]byte("temporarily unavailable"))
			return
		}
	case strings.Contains(target, "fail-hard"):
		w.Header().Set("original_status", "200")
		w.Header().Set("pc_status", "599")
		w.Header().Set("url", target)
		_, _ = w.Write([]byte("permanent failure"))
		return
	}

	body := stubHTML(target)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("original_status", "200")
	w.Header().Set("pc_status", "200")
	w.Header().Set("url", target)
	if q.Get("store") == "true" {
		item := s.store(token, target, body)
		w.Header().Set("rid", item.RID)
		w.Header().Set("stored_at", item.StoredAt)
		w.Header().Set("storage_url", s.srv.URL+"/storage?token="+token+"&rid="+item.RID)
	}
	if q.Get("screenshot") == "true" {
		// The image lands in the JS bucket as its own storage item. Crawlbase
		// stamps the account's normal token into this header even for
		// JS-token crawls; the client re-points it before downloading.
		shot := s.store(jsToken, target, string(s.png))
		w.Header().Set("screenshot_url", s.srv.URL+"/shot?rid="+shot.RID+"&token="+normalToken)
	}
	_, _ = w.Write([]byte(body))
}

// stubHTML builds a small page whose title and body identify the target.
func stubHTML(target string) string {
	return "<html><head><title>Stub Page</title></head><body>" +
		"<nav>skip me</nav><main><h1>Stub Page</h1>" +
		"<p>Stub body for " + target + ". It is long enough to survive markdown extraction.</p>" +
		"</main></body></html>"
}

// store adds an item to the bucket of token and returns it.
func (s *stub) store(token, target, body string) *storedItem {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	item := &storedItem{
		RID:            fmt.Sprintf("rid-%03d", s.seq),
		URL:            target,
		StoredAt:       "2026-09-12T10:00:00Z",
		OriginalStatus: 200,
		PCStatus:       200,
		Body:           body,
	}
	if s.buckets[token] == nil {
		s.buckets[token] = map[string]*storedItem{}
	}
	s.buckets[token][item.RID] = item
	s.order[token] = append(s.order[token], item.RID)
	return item
}

// handleStorage serves GET (fetch one item) and DELETE (remove one item).
func (s *stub) handleStorage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	token, rid, target := q.Get("token"), q.Get("rid"), q.Get("url")

	s.mu.Lock()
	defer s.mu.Unlock()
	bucket := s.buckets[token]

	find := func() *storedItem {
		if rid != "" {
			return bucket[rid]
		}
		for _, id := range s.order[token] {
			if it := bucket[id]; it != nil && it.URL == target {
				return it
			}
		}
		return nil
	}

	switch r.Method {
	case http.MethodDelete:
		item := find()
		if item == nil {
			// Parity with Crawlbase: HTTP 200 carrying an error field.
			writeJSON(w, map[string]any{"error": "RID not found"})
			return
		}
		delete(bucket, item.RID)
		s.dropOrder(token, item.RID)
		writeJSON(w, map[string]any{"rid": item.RID, "status": "deleted"})
	default:
		item := find()
		if item == nil {
			http.Error(w, "Not found in storage", http.StatusNotFound)
			return
		}
		writeJSON(w, item)
	}
}

// dropOrder removes rid from the per-token insertion order. Caller holds s.mu.
func (s *stub) dropOrder(token, rid string) {
	kept := s.order[token][:0]
	for _, id := range s.order[token] {
		if id != rid {
			kept = append(kept, id)
		}
	}
	s.order[token] = kept
}

func (s *stub) handleList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	s.mu.Lock()
	rids := append([]string(nil), s.order[q.Get("token")]...)
	s.mu.Unlock()

	if q.Get("scroll_order") == "desc" {
		for i, j := 0, len(rids)-1; i < j; i, j = i+1, j-1 {
			rids[i], rids[j] = rids[j], rids[i]
		}
	}
	limit := len(rids)
	if n, err := strconv.Atoi(q.Get("limit")); err == nil && n > 0 && n < limit {
		limit = n
	}
	out := map[string]any{"rids": rids[:limit]}
	// A scroll session is only advertised when the caller opted in and
	// more RIDs remain; this is the stub's guess at the real semantics.
	if q.Get("scroll") == "true" && limit < len(rids) {
		out["scroll_id"] = "scroll-session-1"
	}
	writeJSON(w, out)
}

func (s *stub) handleCount(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	n := len(s.buckets[r.URL.Query().Get("token")])
	s.mu.Unlock()
	writeJSON(w, map[string]any{"totalCount": n})
}

func (s *stub) handleBulkGet(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RIDs       []string `json:"rids"`
		AutoDelete bool     `json:"auto_delete"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad bulk body: "+err.Error(), http.StatusBadRequest)
		return
	}
	token := r.URL.Query().Get("token")

	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]map[string]any, 0, len(req.RIDs))
	for _, rid := range req.RIDs {
		item := s.buckets[token][rid]
		if item == nil {
			continue
		}
		out = append(out, map[string]any{
			"rid":             item.RID,
			"url":             item.URL,
			"stored_at":       item.StoredAt,
			"original_status": item.OriginalStatus,
			"pc_status":       item.PCStatus,
			// Bulk bodies arrive base64(gzip(html)) on the real API.
			"body": gzipBase64(item.Body),
		})
		if req.AutoDelete {
			delete(s.buckets[token], rid)
			s.dropOrder(token, rid)
		}
	}
	writeJSON(w, out)
}

func (s *stub) handleBulkDelete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RIDs []string `json:"rids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad bulk_delete body: "+err.Error(), http.StatusBadRequest)
		return
	}
	token := r.URL.Query().Get("token")

	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]map[string]any, 0, len(req.RIDs))
	for _, rid := range req.RIDs {
		if s.buckets[token][rid] == nil {
			out = append(out, map[string]any{"rid": rid, "status": false, "result": "Not Found"})
			continue
		}
		delete(s.buckets[token], rid)
		s.dropOrder(token, rid)
		out = append(out, map[string]any{"rid": rid, "status": true, "result": "Deleted"})
	}
	writeJSON(w, out)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// gzipBase64 encodes a body the way the bulk endpoint does.
func gzipBase64(s string) string {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	_, _ = zw.Write([]byte(s))
	_ = zw.Close()
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

// makePNG renders a small solid image the screenshot path can decode.
func makePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x * 8), G: uint8(y * 8), B: 128, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}
