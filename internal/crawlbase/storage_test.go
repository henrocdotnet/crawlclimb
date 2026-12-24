package crawlbase

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type recorded struct {
	method, path string
	query        map[string]string
	body         map[string]any
	contentType  string
	userAgent    string
}

// storageServer records the last request and serves handler's response.
func storageServer(t *testing.T, handler func(w http.ResponseWriter, r *http.Request)) (*httptest.Server, *recorded) {
	t.Helper()
	rec := &recorded{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.method, rec.path = r.Method, r.URL.Path
		rec.query = map[string]string{}
		for k, v := range r.URL.Query() {
			rec.query[k] = v[0]
		}
		rec.contentType = r.Header.Get("Content-Type")
		rec.userAgent = r.Header.Get("User-Agent")
		rec.body = nil
		if b, _ := io.ReadAll(r.Body); len(b) > 0 {
			_ = json.Unmarshal(b, &rec.body)
		}
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, rec
}

func jsonResp(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

func TestStorageGetByRID(t *testing.T) {
	srv, rec := storageServer(t, func(w http.ResponseWriter, r *http.Request) {
		jsonResp(w, 200, `{"rid":"r1","url":"https://e.com","stored_at":"2026-01-01","original_status":200,"pc_status":200,"body":"<p>x</p>"}`)
	})
	c := newTestClient(t, srv, Config{Token: "n", JSToken: "j", UserAgent: "crawlclimb/t"})
	item, err := c.StorageGet(context.Background(), StorageGetParams{RID: "r1"})
	if err != nil {
		t.Fatal(err)
	}
	want := StorageItem{RID: "r1", URL: "https://e.com", StoredAt: "2026-01-01", OriginalStatus: 200, CBStatus: 200, Body: "<p>x</p>"}
	if *item != want {
		t.Errorf("got %+v", *item)
	}
	if rec.method != "GET" || rec.path != "/storage" || rec.query["format"] != "json" || rec.query["rid"] != "r1" ||
		rec.query["token"] != "n" || rec.query["url"] != "" || rec.userAgent != "crawlclimb/t" {
		t.Errorf("request: %+v", rec)
	}
}

func TestStorageGetByURLUsesJSAndLenientNumbers(t *testing.T) {
	srv, rec := storageServer(t, func(w http.ResponseWriter, r *http.Request) {
		jsonResp(w, 200, `{"rid":"r2","url":"https://e.com/p","original_status":"301","cb_status":"200","body":""}`)
	})
	c := newTestClient(t, srv, Config{Token: "n", JSToken: "j"})
	item, err := c.StorageGet(context.Background(), StorageGetParams{URL: "https://e.com/p", UseJS: true})
	if err != nil {
		t.Fatal(err)
	}
	if item.OriginalStatus != 301 || item.CBStatus != 200 || item.RID != "r2" {
		t.Errorf("got %+v", *item)
	}
	if rec.query["token"] != "j" || rec.query["url"] != "https://e.com/p" || rec.query["rid"] != "" {
		t.Errorf("request: %+v", rec)
	}
	if _, err := c.StorageGet(context.Background(), StorageGetParams{}); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("empty params: %v", err)
	}
}

func TestStorageGetNotFound(t *testing.T) {
	srv, _ := storageServer(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusNotFound)
	})
	c := newTestClient(t, srv, Config{Token: "n"})
	_, err := c.StorageGet(context.Background(), StorageGetParams{RID: "zz"})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != 404 || apiErr.Op != "storage_get" || apiErr.Retryable {
		t.Errorf("got %+v", apiErr)
	}
}

func TestStorageErrorStatusAndRetry(t *testing.T) {
	var hits counter
	srv, _ := storageServer(t, func(w http.ResponseWriter, r *http.Request) {
		if hits.inc() < 3 {
			http.Error(w, "flaky", http.StatusServiceUnavailable)
			return
		}
		jsonResp(w, 200, `{"totalCount": 7}`)
	})
	c := newTestClient(t, srv, Config{Token: "n", Retries: 3})
	n, err := c.StorageCount(context.Background(), false)
	if err != nil || n != 7 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if hits.get() != 3 {
		t.Errorf("hits=%d", hits.get())
	}

	hits.n.Store(0)
	srv2, _ := storageServer(t, func(w http.ResponseWriter, r *http.Request) {
		hits.inc()
		http.Error(w, "forbidden", http.StatusForbidden)
	})
	c = newTestClient(t, srv2, Config{Token: "n", Retries: 3})
	_, err = c.StorageCount(context.Background(), false)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != 403 || apiErr.Message != "forbidden" || apiErr.Retryable {
		t.Errorf("got %v", err)
	}
	if hits.get() != 1 {
		t.Errorf("4xx retried: hits=%d", hits.get())
	}
}

func TestStorageDelete(t *testing.T) {
	srv, rec := storageServer(t, func(w http.ResponseWriter, r *http.Request) {
		jsonResp(w, 200, `{"success":true,"rid":"r1"}`)
	})
	c := newTestClient(t, srv, Config{Token: "n"})
	out, err := c.StorageDelete(context.Background(), "r1", false)
	if err != nil {
		t.Fatal(err)
	}
	if out["success"] != true || rec.method != "DELETE" || rec.path != "/storage" || rec.query["rid"] != "r1" || rec.query["token"] != "n" {
		t.Errorf("out=%v req=%+v", out, rec)
	}
	if _, err := c.StorageDelete(context.Background(), "", false); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("empty rid: %v", err)
	}
}

func TestStorageDeleteErrorIn200(t *testing.T) {
	srv, _ := storageServer(t, func(w http.ResponseWriter, r *http.Request) {
		jsonResp(w, 200, `{"error":"RID not found"}`)
	})
	c := newTestClient(t, srv, Config{Token: "n"})
	_, err := c.StorageDelete(context.Background(), "r1", false)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != 200 || apiErr.Message != "RID not found" || apiErr.Op != "storage_delete" {
		t.Errorf("got %v", err)
	}
}

func TestStorageList(t *testing.T) {
	srv, rec := storageServer(t, func(w http.ResponseWriter, r *http.Request) {
		jsonResp(w, 200, `{"rids":["a","b"],"scroll_id":"s1"}`)
	})
	c := newTestClient(t, srv, Config{Token: "n", JSToken: "j"})
	res, err := c.StorageList(context.Background(), StorageListParams{Limit: 2, Scroll: true, ScrollID: "s0", ScrollOrder: "asc", UseJS: true})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(res.RIDs, ",") != "a,b" || res.ScrollID != "s1" || res.Raw["scroll_id"] != "s1" {
		t.Errorf("got %+v", res)
	}
	if rec.path != "/storage/rids" || rec.query["limit"] != "2" || rec.query["scroll"] != "true" ||
		rec.query["scroll_id"] != "s0" || rec.query["scroll_order"] != "asc" || rec.query["token"] != "j" {
		t.Errorf("req=%+v", rec)
	}

	// scroll must be absent when not requested; bare-array responses normalised.
	srv2, rec2 := storageServer(t, func(w http.ResponseWriter, r *http.Request) {
		jsonResp(w, 200, `["x"]`)
	})
	c = newTestClient(t, srv2, Config{Token: "n"})
	res, err = c.StorageList(context.Background(), StorageListParams{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if _, present := rec2.query["scroll"]; present {
		t.Error("scroll param sent without Scroll=true")
	}
	if len(res.RIDs) != 1 || res.RIDs[0] != "x" || res.ScrollID != "" {
		t.Errorf("got %+v", res)
	}
}

func TestStorageCountVariants(t *testing.T) {
	for _, body := range []string{`{"totalCount":5}`, `{"total_count":5}`, `{"total":5}`, `{"count":"5"}`, `5`} {
		srv, rec := storageServer(t, func(w http.ResponseWriter, r *http.Request) { jsonResp(w, 200, body) })
		c := newTestClient(t, srv, Config{Token: "n"})
		n, err := c.StorageCount(context.Background(), false)
		if err != nil || n != 5 {
			t.Errorf("%s: n=%d err=%v", body, n, err)
		}
		if rec.path != "/storage/total_count" {
			t.Errorf("path=%s", rec.path)
		}
	}
	srv, _ := storageServer(t, func(w http.ResponseWriter, r *http.Request) { jsonResp(w, 200, `{"nothing":1}`) })
	c := newTestClient(t, srv, Config{Token: "n"})
	if _, err := c.StorageCount(context.Background(), false); err == nil {
		t.Error("expected error for missing count field")
	}
}

func TestStorageBulkGet(t *testing.T) {
	var logged []string
	srv, rec := storageServer(t, func(w http.ResponseWriter, r *http.Request) {
		jsonResp(w, 200, `[
			{"rid":"r1","url":"https://e.com/1","stored_at":"t1","original_status":200,"pc_status":200,"body":"`+gzB64(t, "<h1>one</h1>")+`"},
			{"rid":"r2","url":"https://e.com/2","stored_at":"t2","original_status":404,"pc_status":200,"body":"not-base64-gzip!!"},
			{"rid":"r3","url":"https://e.com/3","body":""}
		]`)
	})
	c := newTestClient(t, srv, Config{Token: "n", Logf: func(f string, a ...any) { logged = append(logged, sprintf(f, a...)) }})
	items, err := c.StorageBulkGet(context.Background(), StorageBulkGetParams{RIDs: []string{"r1", "r2", "r3"}, AutoDelete: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 {
		t.Fatalf("items=%d", len(items))
	}
	if items[0].Body != "<h1>one</h1>" || items[0].RID != "r1" || items[0].OriginalStatus != 200 || items[0].CBStatus != 200 {
		t.Errorf("item0=%+v", items[0])
	}
	if items[1].Body != "not-base64-gzip!!" || items[1].OriginalStatus != 404 {
		t.Errorf("item1 should keep raw body: %+v", items[1])
	}
	if items[2].Body != "" {
		t.Errorf("item2=%+v", items[2])
	}
	if !anyLineContains(logged, "r2", "decode") {
		t.Errorf("decode failure not logged: %v", logged)
	}
	if rec.method != "POST" || rec.path != "/storage/bulk" || rec.contentType != "application/json" || rec.query["token"] != "n" {
		t.Errorf("req=%+v", rec)
	}
	rids, _ := rec.body["rids"].([]any)
	if len(rids) != 3 || rec.body["auto_delete"] != true {
		t.Errorf("body=%v", rec.body)
	}
	if _, err := c.StorageBulkGet(context.Background(), StorageBulkGetParams{RIDs: []string{"r1"}}); err != nil {
		t.Fatal(err)
	}
	if _, present := rec.body["auto_delete"]; present {
		t.Error("auto_delete must be omitted when false")
	}
}

// anyLineContains reports whether one line contains every sub.
func anyLineContains(lines []string, subs ...string) bool {
	for _, l := range lines {
		all := true
		for _, sub := range subs {
			all = all && strings.Contains(l, sub)
		}
		if all {
			return true
		}
	}
	return false
}

func TestStorageBulkRIDValidation(t *testing.T) {
	var hits counter
	srv, _ := storageServer(t, func(w http.ResponseWriter, r *http.Request) { hits.inc(); jsonResp(w, 200, `[]`) })
	c := newTestClient(t, srv, Config{Token: "n"})
	ctx := context.Background()
	many := make([]string, 101)
	for i := range many {
		many[i] = "r"
	}
	for name, rids := range map[string][]string{"empty": {}, "nil": nil, "101": many, "blank entry": {"a", " "}} {
		if _, err := c.StorageBulkGet(ctx, StorageBulkGetParams{RIDs: rids}); !errors.Is(err, ErrInvalidParams) {
			t.Errorf("bulk get %s: %v", name, err)
		}
		if _, err := c.StorageBulkDelete(ctx, rids, false); !errors.Is(err, ErrInvalidParams) {
			t.Errorf("bulk delete %s: %v", name, err)
		}
	}
	if hits.get() != 0 {
		t.Error("invalid rids must not hit the network")
	}
	if _, err := c.StorageBulkGet(ctx, StorageBulkGetParams{RIDs: many[:100]}); err != nil {
		t.Errorf("100 rids should be accepted: %v", err)
	}
}

func TestStorageBulkDelete(t *testing.T) {
	srv, rec := storageServer(t, func(w http.ResponseWriter, r *http.Request) {
		jsonResp(w, 200, `[{"rid":"a","status":true},{"rid":"b","status":false,"result":"Not Found"},{"rid":"c","status":"false","result":"boom"}]`)
	})
	c := newTestClient(t, srv, Config{JSToken: "j"})
	res, err := c.StorageBulkDelete(context.Background(), []string{"a", "b", "c"}, false)
	if err != nil {
		t.Fatal(err)
	}
	want := []BulkDeleteResult{{RID: "a", Status: true}, {RID: "b", Result: "Not Found"}, {RID: "c", Result: "boom"}}
	if len(res) != 3 || res[0] != want[0] || res[1] != want[1] || res[2] != want[2] {
		t.Errorf("got %+v", res)
	}
	if rec.method != "POST" || rec.path != "/storage/bulk_delete" || rec.query["token"] != "j" {
		t.Errorf("req=%+v", rec)
	}
	if rids, _ := rec.body["rids"].([]any); len(rids) != 3 {
		t.Errorf("body=%v", rec.body)
	}
}

func TestStorageTokenPickOverWire(t *testing.T) {
	srv, rec := storageServer(t, func(w http.ResponseWriter, r *http.Request) { jsonResp(w, 200, `{"total":1}`) })
	ctx := context.Background()

	c := newTestClient(t, srv, Config{Token: "n", JSToken: "j"})
	if _, err := c.StorageCount(ctx, false); err != nil || rec.query["token"] != "n" {
		t.Errorf("normal preferred: token=%s err=%v", rec.query["token"], err)
	}
	if _, err := c.StorageCount(ctx, true); err != nil || rec.query["token"] != "j" {
		t.Errorf("js requested: token=%s err=%v", rec.query["token"], err)
	}
	c = newTestClient(t, srv, Config{JSToken: "j"})
	if _, err := c.StorageCount(ctx, false); err != nil || rec.query["token"] != "j" {
		t.Errorf("fallback to js: token=%s err=%v", rec.query["token"], err)
	}
	c = newTestClient(t, srv, Config{Token: "n"})
	if _, err := c.StorageCount(ctx, true); !errors.Is(err, ErrJSTokenRequired) {
		t.Errorf("js missing: %v", err)
	}
	c = newTestClient(t, srv, Config{})
	if _, err := c.StorageCount(ctx, false); !errors.Is(err, ErrNoToken) {
		t.Errorf("no token: %v", err)
	}
}

func TestStorageContextCancelled(t *testing.T) {
	srv, _ := storageServer(t, func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	c := newTestClient(t, srv, Config{Token: "n"})
	ctx, cancel := context.WithCancel(context.Background())
	go cancel()
	_, err := c.StorageCount(ctx, false)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
}

func TestStorageUnexpectedBody(t *testing.T) {
	srv, _ := storageServer(t, func(w http.ResponseWriter, r *http.Request) { jsonResp(w, 200, `<html>oops</html>`) })
	c := newTestClient(t, srv, Config{Token: "n"})
	ctx := context.Background()
	var apiErr *APIError
	if _, err := c.StorageGet(ctx, StorageGetParams{RID: "r"}); !errors.As(err, &apiErr) {
		t.Errorf("get: %v", err)
	}
	if _, err := c.StorageList(ctx, StorageListParams{}); !errors.As(err, &apiErr) {
		t.Errorf("list: %v", err)
	}
	if _, err := c.StorageBulkGet(ctx, StorageBulkGetParams{RIDs: []string{"r"}}); !errors.As(err, &apiErr) {
		t.Errorf("bulk get: %v", err)
	}
	if _, err := c.StorageBulkDelete(ctx, []string{"r"}, false); !errors.As(err, &apiErr) {
		t.Errorf("bulk delete: %v", err)
	}
	out, err := c.StorageDelete(ctx, "r", false)
	if err != nil || out["raw"] != "<html>oops</html>" {
		t.Errorf("delete: %v %v", out, err)
	}
}

func TestDecodeBulkBody(t *testing.T) {
	if s, err := decodeBulkBody(gzB64(t, "hello")); err != nil || s != "hello" {
		t.Errorf("%q %v", s, err)
	}
	raw := gzB64(t, "hi")
	if s, err := decodeBulkBody(strings.TrimRight(raw, "=")); err != nil || s != "hi" {
		t.Errorf("raw base64: %q %v", s, err)
	}
	if _, err := decodeBulkBody("aGVsbG8="); err == nil { // valid base64, not gzip
		t.Error("expected gzip error")
	}
}

func TestStorageTransportErrorRedactsToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	srv.Close()
	const token = "secrettoken123"
	c := newTestClient(t, srv, Config{Token: token, Retries: 0})
	_, err := c.StorageCount(context.Background(), false)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || !apiErr.Retryable {
		t.Fatalf("want retryable APIError, got %v", err)
	}
	if strings.Contains(err.Error(), token) || strings.Contains(apiErr.Message, token) {
		t.Errorf("token leaked into error text: %v", err)
	}
}

// TestStorageMalformedResponses pins the "unexpected response: <snippet>"
// message every storage op returns when a 200 body does not parse.
func TestStorageMalformedResponses(t *testing.T) {
	srv, _ := storageServer(t, func(w http.ResponseWriter, r *http.Request) {
		body := "{not json"
		if r.URL.Path == "/storage/rids" && r.URL.Query().Get("limit") == "1" {
			body = "[not json"
		}
		jsonResp(w, 200, body)
	})
	c := newTestClient(t, srv, Config{Token: "n"})
	ctx := context.Background()
	calls := map[string]func() error{
		"storage_get":  func() error { _, err := c.StorageGet(ctx, StorageGetParams{RID: "r"}); return err },
		"storage_list": func() error { _, err := c.StorageList(ctx, StorageListParams{}); return err },
		"storage_list_array": func() error {
			_, err := c.StorageList(ctx, StorageListParams{Limit: 1})
			return err
		},
		"storage_count":       func() error { _, err := c.StorageCount(ctx, false); return err },
		"storage_bulk_get":    func() error { _, err := c.StorageBulkGet(ctx, StorageBulkGetParams{RIDs: []string{"r"}}); return err },
		"storage_bulk_delete": func() error { _, err := c.StorageBulkDelete(ctx, []string{"r"}, false); return err },
	}
	for name, call := range calls {
		err := call()
		var apiErr *APIError
		if !errors.As(err, &apiErr) {
			t.Errorf("%s: err = %v, want *APIError", name, err)
			continue
		}
		op := strings.TrimSuffix(name, "_array")
		if apiErr.Op != op || apiErr.Status != http.StatusOK || !strings.HasPrefix(apiErr.Message, "unexpected response: ") {
			t.Errorf("%s: %+v", name, apiErr)
		}
		if apiErr.Unwrap() == nil {
			t.Errorf("%s: parse error not wrapped", name)
		}
	}
}

// TestStorageHTTPErrors checks that a non-2xx answer surfaces as an
// *APIError carrying the op and status for every storage call.
func TestStorageHTTPErrors(t *testing.T) {
	srv, _ := storageServer(t, func(w http.ResponseWriter, r *http.Request) { jsonResp(w, 404, `{"error":"nope"}`) })
	c := newTestClient(t, srv, Config{Token: "n"})
	ctx := context.Background()
	calls := map[string]func() error{
		"storage_delete":      func() error { _, err := c.StorageDelete(ctx, "r", false); return err },
		"storage_list":        func() error { _, err := c.StorageList(ctx, StorageListParams{}); return err },
		"storage_bulk_get":    func() error { _, err := c.StorageBulkGet(ctx, StorageBulkGetParams{RIDs: []string{"r"}}); return err },
		"storage_bulk_delete": func() error { _, err := c.StorageBulkDelete(ctx, []string{"r"}, false); return err },
	}
	for op, call := range calls {
		var apiErr *APIError
		if err := call(); !errors.As(err, &apiErr) || apiErr.Op != op || apiErr.Status != 404 {
			t.Errorf("%s: err = %v", op, err)
		}
	}
}
