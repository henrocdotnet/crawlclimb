# crawlclimb Design Spec

Authoritative contract for commands, flags, output, and exit codes. Update it when behaviour changes.

Go CLI providing the functionality of `crawlbase-mcp` for AI agents operating in CLI chat prompts, and for humans. Reference sources (shallow clones, not committed): `.temp/crawlbase-mcp/src/` and `.temp/crawlbase-go/`.

## Identity

- Module: `github.com/henryrivera/crawlclimb`
- Binary: `crawlclimb`
- Go: 1.26 (required by the pinned x/net and x/image). Do not add deps without asking.
- Deps: `github.com/spf13/cobra`, `github.com/crawlbase/crawlbase-go`, `github.com/PuerkitoBio/goquery`,
  `github.com/JohannesKaufmann/html-to-markdown/v2`, `golang.org/x/image`, `golang.org/x/net`.
- License MIT. No git commits (user commits manually).
- Temp files go in `.temp/` in the project root only.

## Layout

```
main.go                       # embeds skills/crawlclimb/SKILL.md, calls cli.Main
internal/crawlbase/           # API client: crawl (via crawlbase-go) + storage (net/http) + retry
internal/markdown/            # HTML → markdown extractor (parity with utils/markdown.js)
internal/imageutil/           # screenshot download, decode, resize (>8000px), encode
internal/cli/                 # cobra commands, output formatting, exit codes
skills/crawlclimb/SKILL.md    # agent skill (installed via `crawlclimb install global|local`)
README.md  CLAUDE.md  LICENSE  Makefile  .gitignore  .golangci.yml
```

## Configuration

Env: `CRAWLBASE_TOKEN` (normal), `CRAWLBASE_JS_TOKEN` (JavaScript). Flags override env.
`CRAWLCLIMB_DEBUG=1` ≡ `--debug`.

Global flags (persistent on root):

| flag | default | meaning |
|---|---|---|
| `--json` | false | machine output (see Output) |
| `--token` | env | normal token |
| `--js-token` | env | JS token |
| `--timeout` | 90s | per-request HTTP timeout (duration) |
| `--retries` | 3 | max retries on retryable failures |
| `--debug` | false | verbose diagnostics to stderr |
| `-q/--quiet` | false | suppress stderr summary lines |

## Exit codes

| code | meaning |
|---|---|
| 0 | success (all URLs/items) |
| 1 | request failed (API error, non-chargeable cb_status, not found, any-of-many failed) |
| 2 | usage/validation error (bad flag, missing arg, invalid URL, >100 rids…) |
| 3 | configuration error (required token missing) |

## Output contract

- **stdout** carries the payload only (HTML, markdown, JSON, metadata block). Never mix diagnostics into stdout.
- **stderr** carries one-line summaries (`crawlclimb: crawled <url> original_status=200 cb_status=200 token=normal bytes=45231`) and errors (`crawlclimb: error: <msg>`). `--quiet` suppresses summaries, never errors.
- `--json`: one JSON object per line (NDJSON). One URL/operation → one line. Multi-URL → one line per URL in input order. Failures emit `{"ok":false,"url":...,"error":{"message":...,"status":...,"cb_status":...,"original_status":...}}` on stdout AND the error line on stderr.
- Text mode, multi-URL: each result preceded by a line `=== <url> ===`; failures print `=== <url> === FAILED: <msg>` and continue.
- Markdown/HTML truncation appends `\n\n[Content truncated: showing N of M characters]`.

## Package `internal/crawlbase` API contract

```go
package crawlbase

type Config struct {
    Token     string        // normal token, may be empty
    JSToken   string        // js token, may be empty
    Timeout   time.Duration // default 90s
    Retries   int           // default 3
    BaseURL   string        // default "https://api.crawlbase.com"; tests override
    UserAgent string        // "crawlclimb/<version>"
    Logf      func(format string, args ...any) // nil = no debug logging
    HTTPClient *http.Client // optional; default new client with Timeout
}

func New(cfg Config) (*Client, error)   // never fails on missing tokens; each call errors lazily (ErrNormalTokenRequired / ErrJSTokenRequired) so `storage` works with one token.

type TokenType string // "normal" | "js"

type CrawlParams struct {
    URL               string
    UserAgent         string
    Format            string // "json"|"html"|""
    Device            string // desktop|mobile|tablet
    Country           string
    Session           *int
    SessionStickyProxy *bool
    ProxyPool         string
    CorrelationID     string
    GetCookies        *bool
    CustomHeaders     map[string]string
    AjaxWait          *int  // ms
    PageWait          *int  // ms
    Screenshot        bool
    ScreenshotSelector string
    Mode              string // fullpage|viewport
    Width, Height     *int
    PDF               bool
    Autoparse         bool
    CSSExtractor      map[string]string
    Scraper           string
    Webhook           string
    GetHeaders        *bool
    Store             bool
    StoredData        string
    Scroll            bool
    ScrollInterval    *int
    ForceJS           bool // force JS token regardless of NeedsJSToken
    Extra             map[string]string // raw passthrough query params (--param); typed fields win on key clash
}

// NeedsJSToken mirrors client.js: device || ajax_wait || page_wait || scroll || screenshot || pdf || ForceJS
func (p CrawlParams) NeedsJSToken() bool
// Query encodes non-zero fields as Crawlbase query params (snake_case keys, JSON for maps, "true"/"false" bools, ints as decimal). Excludes url/token.
func (p CrawlParams) Query() map[string]string

type CrawlResult struct {
    URL            string            `json:"url"`
    FinalURL       string            `json:"final_url,omitempty"` // from `url` header if present
    Status         int               `json:"status"`             // HTTP status from Crawlbase
    OriginalStatus int               `json:"original_status"`
    CBStatus       int               `json:"cb_status"`          // pc_status/cb_status header
    TokenType      TokenType         `json:"token_type"`
    Body           string            `json:"body,omitempty"`
    Headers        map[string]string `json:"-"`
    ScreenshotURL  string            `json:"screenshot_url,omitempty"`
    ScreenshotRID  string            `json:"screenshot_rid,omitempty"` // rid query param of ScreenshotURL; image lives in the JS bucket
    RID            string            `json:"rid,omitempty"`
    StoredAt       string            `json:"stored_at,omitempty"`
    StorageURL     string            `json:"storage_url,omitempty"`
    Cookies        map[string]string `json:"cookies,omitempty"`
    Duration       time.Duration     `json:"-"`
}

// Crawl performs GET via crawlbase-go CrawlingAPI (two instances held: normal + js), with retry.
// Success requires: HTTP < 400, cb_status == 200, original_status ∈ {0,200,201,204,301,302,404,410}.
// Failure → *APIError.
func (c *Client) Crawl(ctx context.Context, p CrawlParams) (*CrawlResult, error)

type APIError struct {
    Op             string `json:"op"`              // "crawl","storage_get",...
    Message        string `json:"message"`
    Status         int    `json:"status,omitempty"`          // HTTP status
    CBStatus       int    `json:"cb_status,omitempty"`
    OriginalStatus int    `json:"original_status,omitempty"`
    Retryable      bool   `json:"-"`
}
func (e *APIError) Error() string
var ErrNormalTokenRequired, ErrJSTokenRequired, ErrNoToken error  // sentinel; wrap with %w. CLI maps these → exit 3.
var ErrNotFound error // storage 404; APIError wraps it (errors.Is works)

// ---- Storage (per-token; UseJS selects the JS token's bucket) ----
type StorageItem struct {
    RID            string `json:"rid"`
    URL            string `json:"url"`
    StoredAt       string `json:"stored_at"`
    OriginalStatus int    `json:"original_status"`
    CBStatus       int    `json:"pc_status"`
    Body           string `json:"body"` // decoded plain HTML
}
type StorageGetParams struct { RID, URL string; UseJS bool }
func (c *Client) StorageGet(ctx, StorageGetParams) (*StorageItem, error)      // GET /storage?format=json&rid=|url=
func (c *Client) StorageDelete(ctx, rid string, useJS bool) (map[string]any, error) // DELETE /storage?rid= ; 200 w/ {"error":..} → APIError
type StorageListParams struct { Limit int; Scroll bool; ScrollID string; ScrollOrder string; UseJS bool }
type StorageListResult struct { RIDs []string `json:"rids"`; ScrollID string `json:"scroll_id,omitempty"`; Raw map[string]any `json:"-"` }
func (c *Client) StorageList(ctx, StorageListParams) (*StorageListResult, error) // GET /storage/rids ; only send scroll=true when Scroll
func (c *Client) StorageCount(ctx, useJS bool) (int, error)                      // GET /storage/total_count → totalCount|total_count|total|count
type StorageBulkGetParams struct { RIDs []string; AutoDelete bool; UseJS bool }
func (c *Client) StorageBulkGet(ctx, StorageBulkGetParams) ([]StorageItem, error) // POST /storage/bulk {rids, auto_delete}; body = base64(gzip(html)) → decode; on decode failure keep raw + Logf
type BulkDeleteResult struct { RID string `json:"rid"`; Status bool `json:"status"`; Result string `json:"result,omitempty"` }
func (c *Client) StorageBulkDelete(ctx, rids []string, useJS bool) ([]BulkDeleteResult, error) // POST /storage/bulk_delete {rids}
```

Storage token pick (parity with `pickStorageToken`): UseJS → JS token or ErrJSTokenRequired (no fallback);
else normal token, else JS token, else ErrNoToken. Storage responses: 404 → APIError wrapping ErrNotFound;
≥400 → APIError with body text. Validate rids 1..100 (return usage-type error `ErrInvalidParams` wrapped).

Retry (parity with retry-queue.js, plus free Crawlbase retries): retry on transport error, HTTP 429, HTTP ≥500,
and crawl cb_status ∈ {520,521,522,523}. Backoff `1s * 2^attempt` + up to 10% jitter, honour ctx.
Max attempts = Retries+1. Non-retryable: 4xx (except 429), cb_status other non-200 values, non-chargeable original_status.

Crawl via crawlbase-go: `crawlbase.NewCrawlingAPI(token)`; set `api.Timeout` and `api.HTTPClient` (use cfg.HTTPClient or `&http.Client{Timeout}`).
Set User-Agent: crawlbase-go does not expose header hooks → wrap `http.Client.Transport` with a RoundTripper that sets `User-Agent`.
Read `screenshot_url`, `rid`, `stored_at`, `storage_url`, `url`, `set-cookie` from `res.Headers` (lower-cased; crawlbase-go keeps last value only). Crawlbase does not always send a bare `rid` header on `store=true`; when missing, derive RID from the `rid` query parameter of `storage_url`.
Tests use `httptest` and point `Config.BaseURL` at it — crawlbase-go has unexported `endpoint`; to redirect, use the wrapping RoundTripper to rewrite `req.URL.Host/Scheme` to BaseURL when BaseURL != default. Keep that in one place (`transport.go`).

## Package `internal/markdown` — contract 

```go
package markdown

type Result struct {
    Title   string `json:"title"`
    Excerpt string `json:"excerpt,omitempty"`
    Content string `json:"markdown"`
    URL     string `json:"url"`
    Length  int    `json:"length"`
}
type Extractor struct{ /* configured converter */ }
func New() *Extractor
func (e *Extractor) Extract(html, sourceURL string) (*Result, error)
// Truncate cuts s to max runes (0 = unlimited), appending "\n\n[Content truncated: showing N of M characters]".
func Truncate(s string, max int) (out string, truncated bool)
// Render builds the text-mode document: "# Title\n\n**Summary:** excerpt\n\n<content>". Title "Untitled" when missing.
func Render(r *Result, maxChars int) (string, bool)
```

Parity with `utils/markdown.js`: title = `<title>` → first `<h1>` → `meta[property=og:title]` → "Untitled".
Remove: script, style, noscript, nav, header, footer, aside, and the class/ID selector list from `cleanContent`.
For the `[class*="…"]` group, match class **tokens** with a word-boundary regex (e.g. class tokens matching
`^(ad|ads|advert\w*|banner\w*|promo\w*|carousel\w*|slider\w*|review\w*|comment\w*|related\w*|recommend\w*|suggestion\w*)$`
or containing those as `-`/`_` separated segments) — NOT raw substring, which would strip `header`, `readme`, `thread`, `padding`.
Document this deviation in a code comment. Main-content priority list identical to `contentSelectors`; fallback `body`, then whole doc.
Converter: ATX headings, fenced ``` code, `*` em, `**` strong, inline links; links with empty/`#` href → plain text; relative hrefs resolved against sourceURL (improvement, keep).
Excerpt: strip md syntax, first 200 chars, cut at last `.` if > 100, else `...`. Collapse 3+ blank lines → 2.

## Package `internal/imageutil` 

```go
func Download(ctx, httpClient *http.Client, url string) ([]byte, string /*content-type*/, error)
// FitWithin decodes (jpeg/png/gif/webp via x/image), and if w||h > maxDim scales preserving aspect (draw.CatmullRom), re-encodes JPEG q80. Otherwise returns input unchanged. Returns bytes, width, height, ext ("jpg"/"png"), error.
func FitWithin(data []byte, maxDim int) ([]byte, int, int, string, error)
```

## CLI (`internal/cli`) — commands

Root (`root.go`): `App` struct holding `Stdout, Stderr io.Writer`, global flags, `NewClient()` factory, `version`, `skillMD []byte`.
Commands are constructed as `func newCrawlCmd(app *App) *cobra.Command` etc. and registered in root. Tests exercise via `Execute(ctx, app, args)` with `App.ClientFactory` swapped for a fake implementing the `Crawler` interface (declared in `internal/cli/client.go`: subset of `*crawlbase.Client` methods used).

### `crawlclimb crawl <url>... `
Flags: `--user-agent`, `--device`, `--country`, `--ajax-wait int`, `--page-wait int`, `--screenshot`, `--store`, `--js` (force JS token), `--max-chars int` (0 unlimited), `-o/--output path` (file; when >1 URL a directory, files named `<slug(host+path)>.html`), `--concurrency int` (default 4, max 20), plus passthrough `--param key=value` (repeatable, raw Crawlbase query params for power users).
Text: body → stdout. If `--store`: metadata block (parity `formatStoredMetadata`):
```
Stored <url> in Crawlbase Cloud Storage
RID: ...
Token: normal|js
stored_at: ...
original_status: 200
cb_status: 200
storage_url: ...
```
(+ `Note: no RID returned…` when RID missing.) With `--screenshot`, the body is printed and `screenshot_url` appears only in the stderr summary and the JSON object. JSON: CrawlResult fields + `ok:true`, `body` omitted when `--store`, `truncated` bool.

### `crawlclimb markdown <url>...`
Flags: `--user-agent`, `--device`, `--store`, `--js`, `--max-chars` (default 50000), `-o`, `--concurrency`, `--param`. (No `--raw`: the extractor always applies the content-area heuristics.)
Text: `Render(...)`. `--store` → metadata block as above. JSON: `{ok,url,title,excerpt,markdown,length,truncated,original_status,cb_status,token_type,rid,...}`.

### `crawlclimb screenshot <url>...`
Flags: `--device`, `--page-wait`, `--mode fullpage|viewport`, `--width`, `--height`, `--store`, `--concurrency`, `-o` (file; default `./screenshot-<host>-<YYYYMMDD-HHMMSS>.jpg` in cwd; >1 URL → dir), `--url-only` (don't download; print screenshot_url), `--max-dimension` (default 8000), `--param`.
Requires JS token → exit 3 otherwise. Always sets Screenshot=true, ForceJS=true.
Text: `Screenshot saved: <abs path> (<w>x<h>, <bytes> bytes)\nScreenshot URL: <url> (expires in ~1h)`; `--store` prepends the metadata block (the image is still downloaded unless `--url-only`). Default file name is `screenshot-<host>-<YYYYMMDD-HHMMSS>.<ext>` where ext follows the served format (png/jpg; jpg after a resize). Text adds `Screenshot RID: <rid> (kept in the JS token's storage; remove with: crawlclimb storage delete --js <rid>)`. JSON: `{ok,url,path,width,height,bytes,screenshot_url,screenshot_rid,rid,stored_at,token_type,...}`. Missing screenshot_url → exit 1 with MCP's message.

### `crawlclimb storage …`
- `get (--rid R | --url U) [--as json|html|markdown] [--max-chars 50000] [--js] [-o file]` — `json` (default) prints the item record; `html` body; `markdown` renders with header `_RID: … • stored_at: …_` line (parity).
- `delete <rid> [--js]` — text: `Deleted <rid>`; JSON `{ok,rid,response}`.
- `list [--limit N] [--scroll] [--scroll-id ID] [--order asc|desc] [--js]` — `--limit` 1..1000 (0 = server default, else exit 2). Text: header `Returned N RID(s). No more pages.` or `Returned N RID(s). More available: pass --scroll --scroll-id <id> to continue (session expires after 15s of inactivity).` then one RID per line; JSON: `{ok,count,rids,scroll_id}`.
- `count [--js]` — text `Total: N`; JSON `{ok,total}`.
- `bulk-get <rid>... [--auto-delete] [--as metadata|json|html|markdown] [--max-chars] [--js] [-o file|dir]` — rids also readable from stdin (`-` or piped, one per line); `metadata_only` accepted as an alias of `metadata`. `metadata` default: table/JSON of rid,url,stored_at,original_status,cb_status,byte_length. markdown: sections `## <title>\n_RID: … • stored_at: …_\n\n…` separated by `---`. html: `--- RID x (url) ---\n<body>`.
- `bulk-delete <rid>... [--js]` — rids from args or stdin (`-`); summary `Deleted d/t.` + `Not Found (n): …` + `Failed (n): …`. JSON `{ok,total,deleted,not_found:[...],failed:[...]}`. Exit 1 if any failed (not-found counts as failure? → parity: MCP returns success; we exit 0 but list them).
- `--js` on every storage subcommand; `-` reading for rids; validate 1..100 → exit 2.

### `crawlclimb install <global|local>` / `crawlclimb skill list|show|path`
`internal/cli/agents.go` holds the table of known agents: id, display name, markers (directories under `$HOME` and binaries on PATH for global, project marker directories for local), the user-level and project-level skills directories that vendor's own documentation names, and the URL they were read from. No path is added without a vendor source. Global: claude `~/.claude/skills`, codex `~/.agents/skills`, gemini `~/.gemini/skills`, cursor `~/.cursor/skills`, windsurf `~/.codeium/windsurf/skills`, copilot `~/.copilot/skills`, opencode `~/.config/opencode/skills`, agents `~/.agents/skills`. Project: claude `.claude/skills`, codex `.agents/skills`, gemini `.gemini/skills`, cursor `.cursor/skills`, windsurf `.windsurf/skills`, copilot `.github/skills`, opencode `.opencode/skills`, agents `.agents/skills`. An agent documenting no directory for a scope is global-only: it is omitted from detection and `--all` in that scope, and naming it with `--agent` exits 2.

`install` takes a required scope positional, `global` (alias `user`) or `local` (alias `project`); anything else exits 2. Flags: `--agent ID` (repeatable, comma-separated), `--all`, `--dir DIR`, `--force`, and `--root DIR` (project root for local scope, default the working directory; a non-directory exits 2). Target selection, in order: `--dir` (wins) → `--agent` (unknown id exits 2 listing the valid ids) → `--all` (every detected agent) → detection. Global detection is a marker directory under `$HOME` or the agent's binary on PATH; local detection is the project marker directory under the root, never PATH. With detection: exactly one agent installs there; several prompt on an interactive stdin with a numbered menu on stderr (`Install to [1,2 | all | q]: `, accepting numbers, `all`, or `q` to abort with exit 0) and otherwise — including `--json` — exit 2 naming the detected ids; none exits 1, except in local scope inside a repository (a `.git` entry in the root) on an interactive non-JSON stdin, where the picker offers every local-capable agent because the folder is about to be created. Targets resolving to the same directory are written once. `--force` overwrites. Without it, an existing SKILL.md on an interactive non-JSON stdin triggers `<path> already exists. Overwrite? [y/N]: ` on stderr (y/yes overwrites, anything else skips the target with a `skipped <path>` summary and no failure); off a terminal or with `--json` the target is refused with a hint to pass `--force`. Each target is attempted and the run exits 1 if any failed. Text prints one `Installed skill to <path>` line per target; `--json` emits `{ok,agent,scope,path}` per target and `{ok:false,agent,scope,path,error}` for a refusal.

`skill list [global|local]` prints ID, NAME, SCOPE, SKILLS_DIR, DETECTED, INSTALLED for every known agent (`(unsupported)` when the scope has no documented directory); `--json` adds `supported` and the doc URL. `skill show [file]` prints SKILL.md or a named companion file (`TEST-PROMPT.md`, a self-test prompt); an unknown name exits 2. `install` writes every companion file beside SKILL.md, refreshing them whenever SKILL.md is written. `skill path [global|local]` prints one target per line without writing or prompting, honouring `--dir`, `--agent` and `--root`, falling back to Claude Code's location when nothing is detected. Both scoped subcommands default to `global`.

### `crawlclimb version` — prints `crawlclimb <version> (<go version>)`; JSON `{ok,version,go}`.

Help text must be agent-friendly: every command has `Long` with 2–4 concrete examples and notes on token needs, and mentions `--json`.

## SKILL.md (skills/crawlclimb/SKILL.md)

Frontmatter: `name: crawlclimb`, `description:` positioning it as a fallback fetcher (use only after the built-in fetch fails, or when the user names Crawlbase/crawlclimb, asks for a screenshot, or asks for storage operations), `allowed-tools: Bash(crawlclimb *)`. The body opens with a "When to use" gating section stating the same rule.
Body: when to use, prerequisites (binary on PATH, env tokens), decision guide (markdown first for reading; crawl for raw HTML/selectors; screenshot for visuals; `--store` for batches, then `storage bulk-get --as markdown`), command cheat-sheet, output/exit-code contract, token notes (JS token needed for device/waits/screenshot; storage is per-token → `--js`), pitfalls (scroll session 15s, screenshot url 1h, 100 rid cap, 50k truncation → `--max-chars 0` or `-o file`).

## Testing

- Unit tests per package (`httptest` for client; golden/inline for markdown; cobra execution with fake client for cli).
- `go vet ./...`, `gofmt -l .` clean, `golangci-lint run` clean (config in `.golangci.yml`, default linters + `errcheck`, `staticcheck`, `revive` off if noisy).
- Live smoke (tokens in env, costs credits): `crawlclimb markdown https://example.com`, `crawlclimb storage count`.
