package crawlbase

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// StorageItem is one document in Crawlbase Cloud Storage.
type StorageItem struct {
	RID            string `json:"rid"`
	URL            string `json:"url"`
	StoredAt       string `json:"stored_at"`
	OriginalStatus int    `json:"original_status"`
	CBStatus       int    `json:"pc_status"`
	Body           string `json:"body"` // decoded plain HTML
}

// StorageGetParams selects one stored item by RID or URL.
type StorageGetParams struct {
	RID, URL string
	UseJS    bool
}

// StorageListParams paginates RIDs. Scroll is only sent when true because
// Crawlbase treats the mere presence of the parameter as opting in.
type StorageListParams struct {
	Limit       int
	Scroll      bool
	ScrollID    string
	ScrollOrder string
	UseJS       bool
}

// StorageListResult is the decoded /storage/rids response.
type StorageListResult struct {
	RIDs     []string       `json:"rids"`
	ScrollID string         `json:"scroll_id,omitempty"`
	Raw      map[string]any `json:"-"`
}

// StorageBulkGetParams fetches up to 100 items at once.
type StorageBulkGetParams struct {
	RIDs       []string
	AutoDelete bool
	UseJS      bool
}

// BulkDeleteResult is one entry of the /storage/bulk_delete response.
type BulkDeleteResult struct {
	RID    string `json:"rid"`
	Status bool   `json:"status"`
	Result string `json:"result,omitempty"`
}

// maxBulkRIDs is the Crawlbase cap on rids per bulk request.
const maxBulkRIDs = 100

// StorageGet retrieves a single stored page by RID or URL
// (GET /storage?format=json&rid=|url=). A 404 yields an *APIError
// wrapping ErrNotFound.
func (c *Client) StorageGet(ctx context.Context, p StorageGetParams) (*StorageItem, error) {
	if p.RID == "" && p.URL == "" {
		return nil, fmt.Errorf("%w: rid or url is required", ErrInvalidParams)
	}
	q := url.Values{"format": {"json"}}
	if p.RID != "" {
		q.Set("rid", p.RID)
	}
	if p.URL != "" {
		q.Set("url", p.URL)
	}
	body, err := c.storageRequest(ctx, "storage_get", http.MethodGet, "/storage", q, nil, p.UseJS)
	if err != nil {
		return nil, err
	}
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, &APIError{Op: "storage_get", Message: "unexpected response: " + snippet(body), Status: http.StatusOK, cause: err}
	}
	item := storageItemFromMap(raw)
	return &item, nil
}

// StorageDelete removes one stored item (DELETE /storage?rid=). Crawlbase
// answers HTTP 200 with {"error": "..."} when nothing was deleted; that is
// surfaced as an *APIError with Status 200.
func (c *Client) StorageDelete(ctx context.Context, rid string, useJS bool) (map[string]any, error) {
	if rid == "" {
		return nil, fmt.Errorf("%w: rid is required", ErrInvalidParams)
	}
	body, err := c.storageRequest(ctx, "storage_delete", http.MethodDelete, "/storage", url.Values{"rid": {rid}}, nil, useJS)
	if err != nil {
		return nil, err
	}
	data := map[string]any{}
	if len(bytes.TrimSpace(body)) > 0 {
		if err := json.Unmarshal(body, &data); err != nil {
			data = map[string]any{"raw": string(body)}
		}
	}
	if e, ok := data["error"]; ok && e != nil && fmt.Sprint(e) != "" {
		return nil, &APIError{Op: "storage_delete", Message: fmt.Sprint(e), Status: http.StatusOK}
	}
	return data, nil
}

// StorageList lists RIDs (GET /storage/rids), optionally via scroll
// pagination. The response may be a bare array or an object with
// rids/scroll_id; both are normalised.
func (c *Client) StorageList(ctx context.Context, p StorageListParams) (*StorageListResult, error) {
	q := url.Values{}
	if p.Limit > 0 {
		q.Set("limit", strconv.Itoa(p.Limit))
	}
	if p.Scroll {
		q.Set("scroll", "true")
	}
	if p.ScrollID != "" {
		q.Set("scroll_id", p.ScrollID)
	}
	if p.ScrollOrder != "" {
		q.Set("scroll_order", p.ScrollOrder)
	}
	body, err := c.storageRequest(ctx, "storage_list", http.MethodGet, "/storage/rids", q, nil, p.UseJS)
	if err != nil {
		return nil, err
	}
	out := &StorageListResult{RIDs: []string{}}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		var arr []any
		if err := json.Unmarshal(trimmed, &arr); err != nil {
			return nil, &APIError{Op: "storage_list", Message: "unexpected response: " + snippet(body), Status: http.StatusOK, cause: err}
		}
		out.RIDs = stringSlice(arr)
		out.Raw = map[string]any{"rids": arr}
		return out, nil
	}
	var raw map[string]any
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		return nil, &APIError{Op: "storage_list", Message: "unexpected response: " + snippet(body), Status: http.StatusOK, cause: err}
	}
	out.Raw = raw
	if arr, ok := raw["rids"].([]any); ok {
		out.RIDs = stringSlice(arr)
	}
	if sid, ok := raw["scroll_id"]; ok && sid != nil {
		out.ScrollID = fmt.Sprint(sid)
	}
	return out, nil
}

// StorageCount returns the number of stored documents
// (GET /storage/total_count), reading totalCount|total_count|total|count.
func (c *Client) StorageCount(ctx context.Context, useJS bool) (int, error) {
	body, err := c.storageRequest(ctx, "storage_count", http.MethodGet, "/storage/total_count", nil, nil, useJS)
	if err != nil {
		return 0, err
	}
	trimmed := bytes.TrimSpace(body)
	if n, err := strconv.Atoi(string(trimmed)); err == nil {
		return n, nil
	}
	var raw map[string]any
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		return 0, &APIError{Op: "storage_count", Message: "unexpected response: " + snippet(body), Status: http.StatusOK, cause: err}
	}
	for _, k := range []string{"totalCount", "total_count", "total", "count"} {
		if v, ok := raw[k]; ok {
			if n, ok := toInt(v); ok {
				return n, nil
			}
		}
	}
	return 0, &APIError{Op: "storage_count", Message: "no count field in response: " + snippet(body), Status: http.StatusOK}
}

// StorageBulkGet fetches up to 100 items (POST /storage/bulk). Bodies
// arrive as base64(gzip(html)) and are decoded; on decode failure the raw
// value is kept and a debug line is logged.
func (c *Client) StorageBulkGet(ctx context.Context, p StorageBulkGetParams) ([]StorageItem, error) {
	if err := validateRIDs(p.RIDs); err != nil {
		return nil, err
	}
	payload := map[string]any{"rids": p.RIDs}
	if p.AutoDelete {
		payload["auto_delete"] = true
	}
	body, err := c.storageRequest(ctx, "storage_bulk_get", http.MethodPost, "/storage/bulk", nil, payload, p.UseJS)
	if err != nil {
		return nil, err
	}
	var raw []map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, &APIError{Op: "storage_bulk_get", Message: "unexpected response: " + snippet(body), Status: http.StatusOK, cause: err}
	}
	items := make([]StorageItem, 0, len(raw))
	for _, m := range raw {
		item := storageItemFromMap(m)
		if item.Body != "" {
			if decoded, err := decodeBulkBody(item.Body); err == nil {
				item.Body = decoded
			} else {
				c.logf("storage_bulk_get: failed to decode body for rid=%s: %v", item.RID, err)
			}
		}
		items = append(items, item)
	}
	return items, nil
}

// StorageBulkDelete deletes up to 100 items (POST /storage/bulk_delete).
func (c *Client) StorageBulkDelete(ctx context.Context, rids []string, useJS bool) ([]BulkDeleteResult, error) {
	if err := validateRIDs(rids); err != nil {
		return nil, err
	}
	body, err := c.storageRequest(ctx, "storage_bulk_delete", http.MethodPost, "/storage/bulk_delete", nil, map[string]any{"rids": rids}, useJS)
	if err != nil {
		return nil, err
	}
	var raw []map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, &APIError{Op: "storage_bulk_delete", Message: "unexpected response: " + snippet(body), Status: http.StatusOK, cause: err}
	}
	out := make([]BulkDeleteResult, 0, len(raw))
	for _, m := range raw {
		r := BulkDeleteResult{RID: stringField(m, "rid"), Result: stringField(m, "result")}
		switch v := m["status"].(type) {
		case bool:
			r.Status = v
		case string:
			r.Status = strings.EqualFold(v, "true")
		}
		out = append(out, r)
	}
	return out, nil
}

// storageRequest is the chokepoint for storage calls: token selection,
// URL building, retry, and status classification. It returns the raw
// response body on HTTP < 400.
func (c *Client) storageRequest(ctx context.Context, op, method, path string, q url.Values, body any, useJS bool) ([]byte, error) {
	tt, err := c.storageToken(useJS)
	if err != nil {
		return nil, err
	}
	token := c.token(tt)

	var payload []byte
	if body != nil {
		payload, err = json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("crawlbase: %s: encode body: %w", op, err)
		}
	}
	values := url.Values{"token": {token}}
	for k, vs := range q {
		for _, v := range vs {
			values.Add(k, v)
		}
	}
	u := *c.baseURL
	u.Path = strings.TrimRight(u.Path, "/") + path
	u.RawQuery = values.Encode()
	c.logf("%s: %s %s token=%s(%s)", op, method, u.Path, tt, redact(token))

	return withRetry(ctx, c, op, func(ctx context.Context) ([]byte, error) {
		var rdr io.Reader
		if payload != nil {
			rdr = bytes.NewReader(payload)
		}
		req, err := http.NewRequestWithContext(ctx, method, u.String(), rdr)
		if err != nil {
			return nil, fmt.Errorf("crawlbase: %s: build request: %w", op, err)
		}
		req.Header.Set("User-Agent", c.cfg.UserAgent)
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := c.http.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, &APIError{Op: op, Message: redactErr(err, token), Retryable: true, cause: err}
		}
		defer resp.Body.Close() //nolint:errcheck // read-only body
		data, err := io.ReadAll(resp.Body)
		if err != nil {
			return nil, &APIError{Op: op, Message: "read response: " + err.Error(), Status: resp.StatusCode, Retryable: true, cause: err}
		}
		c.logf("%s: status=%d bytes=%d", op, resp.StatusCode, len(data))
		switch {
		case resp.StatusCode == http.StatusNotFound:
			return nil, &APIError{Op: op, Message: "Not found in storage", Status: resp.StatusCode, cause: ErrNotFound}
		case resp.StatusCode >= 400:
			msg := strings.TrimSpace(string(data))
			if msg == "" {
				msg = "Storage request failed"
			}
			return nil, &APIError{Op: op, Message: msg, Status: resp.StatusCode, Retryable: retryableHTTP(resp.StatusCode)}
		}
		return data, nil
	})
}

// validateRIDs enforces the 1..100 bulk cap and non-empty entries.
func validateRIDs(rids []string) error {
	if len(rids) < 1 || len(rids) > maxBulkRIDs {
		return fmt.Errorf("%w: rids must contain between 1 and %d entries, got %d", ErrInvalidParams, maxBulkRIDs, len(rids))
	}
	for i, r := range rids {
		if strings.TrimSpace(r) == "" {
			return fmt.Errorf("%w: rids[%d] is empty", ErrInvalidParams, i)
		}
	}
	return nil
}

// decodeBulkBody reverses base64(gzip(html)).
func decodeBulkBody(s string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil {
		raw, err = base64.RawStdEncoding.DecodeString(strings.TrimSpace(s))
		if err != nil {
			return "", fmt.Errorf("base64: %w", err)
		}
	}
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return "", fmt.Errorf("gzip: %w", err)
	}
	defer zr.Close() //nolint:errcheck // read-only
	out, err := io.ReadAll(zr)
	if err != nil {
		return "", fmt.Errorf("gunzip: %w", err)
	}
	return string(out), nil
}

// storageItemFromMap decodes a storage record leniently: numeric fields
// may arrive as JSON numbers or strings.
func storageItemFromMap(m map[string]any) StorageItem {
	item := StorageItem{
		RID:      stringField(m, "rid"),
		URL:      stringField(m, "url"),
		StoredAt: stringField(m, "stored_at"),
		Body:     stringField(m, "body"),
	}
	item.OriginalStatus, _ = toInt(m["original_status"])
	if v, ok := toInt(m["cb_status"]); ok {
		item.CBStatus = v
	} else {
		item.CBStatus, _ = toInt(m["pc_status"])
	}
	return item
}

func stringField(m map[string]any, k string) string {
	switch v := m[k].(type) {
	case nil:
		return ""
	case string:
		return v
	default:
		return fmt.Sprint(v)
	}
}

func stringSlice(arr []any) []string {
	out := make([]string, 0, len(arr))
	for _, v := range arr {
		if v != nil {
			out = append(out, fmt.Sprint(v))
		}
	}
	return out
}

func toInt(v any) (int, bool) {
	switch n := v.(type) {
	case float64:
		return int(n), true
	case int:
		return n, true
	case json.Number:
		i, err := n.Int64()
		return int(i), err == nil
	case string:
		i, err := strconv.Atoi(strings.TrimSpace(n))
		return i, err == nil
	default:
		return 0, false
	}
}

// snippet truncates a body for error messages.
func snippet(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 200 {
		return s[:200] + "…"
	}
	return s
}
