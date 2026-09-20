# crawlclimb

A Go CLI that gives AI agents and humans the functionality of the [Crawlbase MCP server](https://github.com/crawlbase/crawlbase-mcp) as plain shell commands: crawl a URL to HTML, extract clean markdown, capture screenshots, and manage Crawlbase Cloud Storage.

Built for agents first. Output is predictable: payload on stdout, diagnostics on stderr, `--json` for NDJSON, meaningful exit codes.

## Install

```bash
go install github.com/henryrivera/crawlclimb@latest
```

From source:

```bash
git clone https://github.com/henryrivera/crawlclimb
cd crawlclimb
make build      # produces ./crawlclimb
make install    # installs into $GOBIN
```

Requires Go 1.26+.

## Configuration

Get free Normal and JavaScript tokens at [crawlbase.com](https://crawlbase.com/signup).

| Env var | Flag | Purpose |
|---|---|---|
| `CRAWLBASE_TOKEN` | `--token` | Normal token (static HTML) |
| `CRAWLBASE_JS_TOKEN` | `--js-token` | JavaScript token (rendered pages, screenshots) |
| `CRAWLCLIMB_DEBUG=1` | `--debug` | Verbose diagnostics to stderr |

Flags override env. A missing required token exits 3.

```bash
export CRAWLBASE_TOKEN=your_token
export CRAWLBASE_JS_TOKEN=your_js_token
```

## Quick start

```bash
crawlclimb markdown https://example.com                  # read a page as markdown
crawlclimb crawl https://example.com -o page.html        # raw HTML to a file
crawlclimb screenshot https://example.com                # image saved to ./screenshot-<host>-<ts>.<ext>
crawlclimb crawl --store https://a.com https://b.com     # batch into Cloud Storage
crawlclimb storage list --limit 20                       # list stored RIDs
crawlclimb install global                                # teach your chat agents about this tool
crawlclimb markdown --json https://example.com           # one JSON object per line
```

## Global flags

Persistent on every command.

| Flag | Default | Meaning |
|---|---|---|
| `--json` | false | NDJSON output, one object per URL/operation |
| `--token` | `$CRAWLBASE_TOKEN` | Normal token |
| `--js-token` | `$CRAWLBASE_JS_TOKEN` | JavaScript token |
| `--timeout` | `90s` | Per-request HTTP timeout (duration) |
| `--retries` | `3` | Max retries on retryable failures |
| `--debug` | false | Verbose diagnostics to stderr |
| `-q`, `--quiet` | false | Suppress stderr summaries (never errors) |

## Output and exit codes

- **stdout** carries the payload only: HTML, markdown, JSON, or a metadata block. Diagnostics never touch stdout.
- **stderr** carries one-line summaries and errors:
  ```
  crawlclimb: crawled https://example.com original_status=200 cb_status=200 token=normal bytes=45231
  crawlclimb: error: <msg>
  ```
- `--json` emits NDJSON, one object per URL in input order. Failures emit
  `{"ok":false,"url":"...","error":{"message":"...","status":...,"cb_status":...,"original_status":...}}`
  on stdout plus the error line on stderr.
- Text mode with more than one URL prefixes each result with `=== <url> ===`; a failed URL prints
  `=== <url> === FAILED: <msg>` and the run continues.
- Truncated content appends `\n\n[Content truncated: showing N of M characters]`.

| Exit | Meaning |
|---|---|
| 0 | Success for all URLs and items |
| 1 | Request failed (API error, non-chargeable `cb_status`, not found, any of many URLs failed) |
| 2 | Usage or validation error (bad flag, missing arg, invalid URL, more than 100 RIDs) |
| 3 | Configuration error (required token missing) |

## Command reference

### `crawlclimb crawl <url>...`

Fetch raw HTML. With `--store` the body goes to Crawlbase Cloud Storage and only metadata is printed.

| Flag | Default | Notes |
|---|---|---|
| `--user-agent` | | Custom UA string |
| `--device` | | `desktop`, `mobile`, `tablet`. Requires JS token |
| `--country` | | Geo-targeting country code |
| `--ajax-wait` | | ms. Requires JS token |
| `--page-wait` | | ms. Requires JS token |
| `--screenshot` | false | Also produce a `screenshot_url`. Requires JS token |
| `--store` | false | Push to Cloud Storage, print metadata instead of body |
| `--js` | false | Force the JS token |
| `--max-chars` | 0 | Truncate body. `0` means unlimited |
| `-o`, `--output` | | File path. With more than one URL a directory; files named `<slug>.html` |
| `--concurrency` | 4 | Parallel URLs, max 20 |
| `--param key=value` | | Repeatable raw Crawlbase query param passthrough |

```bash
crawlclimb crawl https://example.com
crawlclimb crawl --device mobile --page-wait 3000 https://spa.example.com
crawlclimb crawl --store https://a.com https://b.com https://c.com
crawlclimb crawl --json https://example.com | jq -r .cb_status
```

Text output is the HTML body. With `--store`, the metadata block (note that `storage_url` embeds your token):

```
Stored https://example.com in Crawlbase Cloud Storage
RID: 1234567890
Token: normal
stored_at: 2026-09-12T10:00:00Z
original_status: 200
cb_status: 200
storage_url: https://api.crawlbase.com/storage?token=...&rid=...
```

JSON output carries the crawl result fields plus `ok:true` and `truncated`; `body` is omitted when `--store` is set.

### `crawlclimb markdown <url>...`

Crawl and convert to clean markdown. Use this first when the goal is reading a page.

| Flag | Default | Notes |
|---|---|---|
| `--user-agent` | | Custom UA string |
| `--device` | | `desktop`, `mobile`, `tablet`. Requires JS token |
| `--store` | false | Store the original HTML, print metadata only |
| `--js` | false | Force the JS token |
| `--max-chars` | 50000 | `0` means unlimited |
| `-o`, `--output` | | File, or directory with more than one URL |
| `--concurrency` | 4 | Parallel URLs, max 20 |
| `--param key=value` | | Raw Crawlbase query params |

```bash
crawlclimb markdown https://example.com
crawlclimb markdown --max-chars 0 -o article.md https://news.example.com/story
crawlclimb markdown --json https://example.com | jq -r .title
```

Text output:

```
# Page Title

**Summary:** first 200 characters of the extracted text...

<markdown content>
```

JSON: `{ok, url, title, excerpt, markdown, length, truncated, original_status, cb_status, token_type, rid, ...}`.

### `crawlclimb screenshot <url>...`

Capture a page image. Always uses the JS token; without one the command exits 3.

| Flag | Default | Notes |
|---|---|---|
| `--device` | | `desktop`, `mobile`, `tablet` |
| `--page-wait` | | ms before capture |
| `--mode` | `fullpage` | `fullpage` or `viewport` |
| `--width`, `--height` | | Pixels, only with `--mode viewport` |
| `--store` | false | Store the underlying HTML page (not the image) under the JS token; the image is still downloaded |
| `-o`, `--output` | `./screenshot-<host>-<YYYYMMDD-HHMMSS>.<ext>` | File, or directory with more than one URL. `ext` follows the served format, `jpg` or `png` |
| `--url-only` | false | Do not download; print the `screenshot_url` |
| `--max-dimension` | 8000 | Images larger than this are scaled down and re-encoded as JPEG |
| `--param key=value` | | Raw Crawlbase query params |

```bash
crawlclimb screenshot https://example.com
crawlclimb screenshot --mode viewport --width 1280 --height 800 -o hero.jpg https://example.com
crawlclimb screenshot --url-only https://example.com
```

Text output:

```
Screenshot saved: /abs/path/screenshot-example.com-20260912-100000.jpg (1280x4200, 412331 bytes)
Screenshot URL: https://... (expires in ~1h)
Screenshot RID: cbd65849... (kept in the JS token's storage; remove with: crawlclimb storage delete --js cbd65849...)
```

JSON: `{ok, url, path, width, height, bytes, screenshot_url, screenshot_rid, rid, stored_at, token_type, ...}`.

The image is also kept in the JS token's storage bucket under `screenshot_rid`. Remove it with `crawlclimb storage delete --js <screenshot_rid>` once the file is saved.

### `crawlclimb storage ...`

Cloud Storage holds pages crawled with `--store`. Storage is per token: pass `--js` on every subcommand when the item was stored under the JS token (that is, the crawl reported `token=js`). Every subcommand accepts `--js`.

**`storage get (--rid R | --url U) [--as json|html|markdown] [--max-chars 50000] [--js] [-o file]`**

`json` (default) prints the full stored record, `html` prints the body, `markdown` renders it with a `_RID: … • stored_at: …_` header line.

```bash
crawlclimb storage get --rid 1234567890 --as markdown
crawlclimb storage get --url https://example.com --as html -o page.html
```

**`storage delete <rid> [--js]`** prints `Deleted <rid>` in text mode; `--json` gives `{ok, rid, response}`.

**`storage list [--limit N] [--scroll] [--scroll-id ID] [--order asc|desc] [--js]`**

Text prints a header line then one RID per line. JSON: `{ok, count, rids, scroll_id}`. Scroll sessions expire after 15 s of inactivity, so continue promptly.

```bash
crawlclimb storage list --limit 100 --scroll
crawlclimb storage list --scroll --scroll-id <id>
```

**`storage count [--js]`** prints `Total: N`. JSON: `{ok, total}`.

**`storage bulk-get <rid>... [--auto-delete] [--as metadata|json|html|markdown] [--max-chars] [--js] [-o file|dir]`**

Up to 100 RIDs per call. RIDs can be read from stdin with `-` or a pipe, one per line. With `-o` pointing at a directory, one file per item is written. `metadata` (default) prints `rid, url, stored_at, original_status, cb_status, byte_length`; `markdown` prints `## <title>` sections separated by `---`; `html` prints `--- RID x (url) ---` sections.

```bash
crawlclimb storage list --limit 50 --json | jq -r '.rids[]' | crawlclimb storage bulk-get - --as markdown
crawlclimb storage bulk-get RID1 RID2 --auto-delete --as html -o pages/
```

**`storage bulk-delete <rid>... [--js]`**

RIDs from arguments or stdin (`-`). Irreversible.

```
Deleted 8/10.
Not Found (1): RID9
Failed (1): RID10
```

JSON: `{ok, total, deleted, not_found:[...], failed:[...]}`. Exit 1 if any delete failed; not-found items are listed but do not fail the run.

### `crawlclimb install <global|local>`

Installs the embedded Agent Skill (`SKILL.md`, plus the companion `TEST-PROMPT.md` self-test) where chat agents look for it. The scope is required: `global` writes into your own directories (`~/.claude/skills`, …; alias `user`), `local` writes into the project (`.claude/skills` under `--root`, default the current directory; alias `project`) so it can be committed with the repository.

Flags: `--agent ID` (repeatable and comma-separated), `--all`, `--dir DIR`, `--force`, and `--root DIR` for local scope. Target selection: `--dir` wins, then `--agent`, then `--all`, then detection — one agent detected installs straight away, several prompt on a terminal, and with `--json` or a non-terminal stdin the command exits 2 asking for `--agent` or `--all`. In local scope inside a repository (a `.git` directory) the prompt also appears when no agent folder exists yet, because the folder is about to be created. Nothing detected exits 1. An existing file prompts `Overwrite? [y/N]` on a terminal; off a terminal or with `--json` it is refused unless `--force`. Every target is attempted, targets sharing a directory are written once, and the run exits 1 if any failed. JSON emits `{ok, agent, scope, path}` per target.

```bash
crawlclimb install global
crawlclimb install global --agent claude --agent codex --force
crawlclimb install local                      # .claude/skills, .cursor/skills, … in this repo
crawlclimb install local --root ../myrepo --agent cursor --json
```

### `crawlclimb skill list|show|path`

**`skill list [global|local]`** prints the known agents: id, name, scope, skills directory for that scope, whether the agent was detected, whether the skill is installed. JSON adds the vendor documentation URL each path came from. An agent with no documented directory for the scope is shown as `(unsupported)`.

**`skill show [file]`** prints `SKILL.md`, or a companion file such as `TEST-PROMPT.md`; **`skill path [global|local] [--agent ID] [--dir DIR] [--root DIR]`** prints the install targets without writing.

### `crawlclimb version`

Prints `crawlclimb <version> (<go version>)`. JSON: `{version}`.

## Agent integration

Install the bundled skill so your chat agent knows when and how to reach for the tool:

```bash
crawlclimb install global     # your own agents (prompts when several are found)
crawlclimb install local      # this repository, committed with it
crawlclimb skill list local   # what is supported, detected, installed for a scope
crawlclimb skill show TEST-PROMPT.md   # self-test prompt to paste into the agent
```

After installing, paste the self-test prompt into the agent. It checks the binary, both tokens, a screenshot, a storage round trip, and four sites known for aggressive bot blocking (Zillow, Leboncoin, Amazon, G2) and ends with a pass/fail table.

Supported agents, with the user-level and project-level directory each one loads skills from:

| id | Agent | Global path | Project path |
|---|---|---|---|
| `claude` | Claude Code | `~/.claude/skills` | `.claude/skills` |
| `codex` | Codex CLI | `~/.agents/skills` | `.agents/skills` |
| `gemini` | Gemini CLI | `~/.gemini/skills` | `.gemini/skills` |
| `cursor` | Cursor | `~/.cursor/skills` | `.cursor/skills` |
| `windsurf` | Windsurf | `~/.codeium/windsurf/skills` | `.windsurf/skills` |
| `copilot` | GitHub Copilot CLI | `~/.copilot/skills` | `.github/skills` |
| `opencode` | OpenCode | `~/.config/opencode/skills` | `.opencode/skills` |
| `agents` | Cross-agent convention | `~/.agents/skills` | `.agents/skills` |

Every path is the one that vendor's own documentation names; `internal/cli/agents.go` records the URL next to each entry. Codex CLI reads the shared `.agents/skills` in both scopes, so installing for `codex` and `agents` writes one file. Local detection looks for the project marker directory (`.claude/`, `.cursor/`, `.github/`, …) under the root.

Or copy it by hand:

```bash
mkdir -p ~/.claude/skills/crawlclimb
cp skills/crawlclimb/SKILL.md ~/.claude/skills/crawlclimb/
```

The skill covers the decision guide (markdown for reading, crawl for raw HTML and selectors, screenshot for visuals, `--store` for batches), the output contract, token rules, and the pitfalls worth knowing before the first call.

## MCP tool to CLI command

| crawlbase-mcp tool | crawlclimb command |
|---|---|
| `crawl` | `crawlclimb crawl <url>...` |
| `crawl_markdown` | `crawlclimb markdown <url>...` |
| `crawl_screenshot` | `crawlclimb screenshot <url>...` |
| `storage_get` | `crawlclimb storage get --rid R \| --url U` |
| `storage_delete` | `crawlclimb storage delete <rid>` |
| `storage_list` | `crawlclimb storage list` |
| `storage_count` | `crawlclimb storage count` |
| `storage_bulk_get` | `crawlclimb storage bulk-get <rid>...` |
| `storage_bulk_delete` | `crawlclimb storage bulk-delete <rid>...` |

Tool arguments map to flags of the same name in kebab-case: `use_js_token` becomes `--js`, `ajax_wait` becomes `--ajax-wait`, `as=metadata_only` becomes `--as metadata`.

## Differences from crawlbase-mcp

- **No HTTP server mode.** No stdio transport, no `POST /mcp`, no per-request token headers. Tokens come from env or flags.
- **Multi-URL and concurrency.** `crawl`, `markdown`, and `screenshot` accept several URLs and run them in parallel (`--concurrency`, default 4, max 20). The MCP handles one URL per call.
- **Smarter markdown cleaning.** The MCP strips elements by raw substring match on class and ID, which also removes legitimate content such as `header`, `readme`, `thread`, and `padding`. crawlclimb matches class tokens on word boundaries instead.
- **Screenshots go to a file.** The MCP returns base64 image data inline. crawlclimb writes the served image (JPEG or PNG; JPEG after a resize) to disk and prints the path, dimensions, and byte size, so nothing huge lands in a chat transcript. `--url-only` skips the download entirely.
- **Explicit truncation.** Content limits are a flag (`--max-chars`, `0` for unlimited) and truncation reports exact counts rather than a fixed hard-coded 50 000 characters.
- **Passthrough params.** `--param key=value` exposes Crawlbase query parameters the MCP does not surface.
- **Machine output and exit codes.** `--json` NDJSON plus the exit-code contract replace MCP `isError` responses.

## Development

```bash
make build       # build ./crawlclimb with version from git describe
make install     # go install
make test        # go test ./...
make vet         # go vet ./...
make fmt         # gofmt -w
make fmt-check   # fail if any file needs gofmt
make lint        # golangci-lint run
make clean       # remove binary and dist/
make smoke       # live check: markdown https://example.com, storage count (needs tokens)
make e2e         # end-to-end tests against a stub server (no tokens, no credits)
make e2e-live    # end-to-end tests against the real API (needs tokens, costs credits)
```

### End-to-end tests

`e2e/` builds the binary and drives it as a subprocess, asserting stdout,
stderr and exit code separately. The default suite points the binary at an
in-process stub of the Crawlbase API through the `CRAWLBASE_BASE_URL`
environment variable — a test-only hook, not part of the supported CLI
surface — so it needs no tokens and spends no credits. The `live` build tag
adds a small real-API flow (`make e2e-live`): crawl to markdown, store one
page, read it back, delete that one RID. It never lists and deletes in bulk.

Layout:

```
main.go                 embeds skills/crawlclimb/SKILL.md, calls cli.Main
internal/crawlbase/     API client: crawl, storage, retry
internal/markdown/      HTML to markdown extraction
internal/imageutil/     screenshot download, decode, resize, encode
internal/cli/           cobra commands, output formatting, exit codes
skills/crawlclimb/      the Claude Code skill
```

Every package carries unit tests. `go vet`, `gofmt -l .`, and `golangci-lint run` must be clean before a change is done.

## License

MIT. See [LICENSE](LICENSE).
