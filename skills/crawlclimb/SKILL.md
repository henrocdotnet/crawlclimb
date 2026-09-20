---
name: crawlclimb
description: Fallback web fetcher backed by the Crawlbase API, for pages the built-in fetch tool cannot get. Use ONLY when a built-in fetch has failed (403, 429, challenge or "Access Denied" page, empty or JS-only body, timeout) or when the user explicitly asks for Crawlbase or crawlclimb. Also covers Crawlbase Cloud Storage (store pages, list/get/delete stored RIDs) and verifying the crawlclimb install. Trigger phrases include "use crawlbase", "use crawlclimb", "crawl this with crawlbase", "the fetch was blocked", "screenshot this site", "save these pages to storage", "test crawlclimb".
allowed-tools: Bash(crawlclimb *)
---

# crawlclimb

CLI for the Crawlbase API. Fetches live web pages that are behind JS rendering, proxies, or anti-bot defences. Every call costs Crawlbase credits and routes through third-party proxies, so it is a fallback, not the default.

## When to use

1. Try the built-in fetch tool first for any URL. Do not reach for crawlclimb on a fresh request.
2. Escalate to crawlclimb only when that fetch failed: HTTP 403/429/5xx, a challenge or "Access Denied" / "Just a moment" page, an empty or script-only body, a timeout, or content that needs JavaScript rendering. Say in one line that the built-in fetch failed and you are retrying through Crawlbase.
3. Use it directly, without a prior fetch, only when the user names Crawlbase or crawlclimb, asks for a screenshot, or asks for Cloud Storage operations.
4. Do not use it for pages the built-in fetch already returned, and do not batch-crawl on your own initiative.

## Prerequisites

```bash
crawlclimb version                    # binary on PATH
echo "${CRAWLBASE_TOKEN:+normal} ${CRAWLBASE_JS_TOKEN:+js}"   # tokens present
```

Missing token exits 3. Normal token handles static HTML. JS token is required for `--device`, `--page-wait`, `--ajax-wait`, `--screenshot`, scroll, and PDF.

## Which command

| Goal | Command |
|---|---|
| Read a page's content | `markdown` |
| Need raw HTML, selectors, or scripts | `crawl` |
| Check what a page looks like | `screenshot` |
| Many URLs to process later | `crawl --store`, then `storage bulk-get --as markdown` |
| Retrieve or clean up stored pages | `storage get` / `list` / `count` / `bulk-get` / `bulk-delete` |

Default to `markdown`. It is the cheapest in tokens and usually the answer.

## Cheat sheet

```bash
crawlclimb markdown <url>...            # --device --js --max-chars 50000 -o --concurrency --store
crawlclimb crawl <url>...               # --device --country --page-wait --ajax-wait --screenshot --store --js --max-chars 0 -o --concurrency
crawlclimb screenshot <url>...          # --device --page-wait --mode fullpage|viewport --width --height --url-only -o --max-dimension 8000
crawlclimb storage get --rid R|--url U  # --as json|html|markdown --max-chars --js -o
crawlclimb storage list                 # --limit --scroll --scroll-id --order asc|desc --js
crawlclimb storage count                # --js
crawlclimb storage bulk-get <rid>...    # --as metadata|json|html|markdown --auto-delete --max-chars --js -o
crawlclimb storage bulk-delete <rid>... # --js
crawlclimb storage delete <rid>         # --js
crawlclimb install global|local         # --agent claude|codex|gemini|cursor|windsurf|copilot|opencode|agents --all --dir --root --force
crawlclimb skill list [global|local]    # which agents are detected, where skills go, what is installed
crawlclimb skill show TEST-PROMPT.md    # self-test prompt for this skill
```

Global: `--json --token --js-token --timeout 90s --retries 3 --debug -q/--quiet`.
`--param key=value` (repeatable) passes raw Crawlbase query params on the crawl commands.

## Reading output

- stdout is payload only. stderr carries the summary line (`crawlclimb: crawled <url> original_status=200 cb_status=200 token=normal bytes=45231`) and errors. `--quiet` drops summaries.
- `--json` gives NDJSON, one object per URL in input order. Parse with `jq -r`.
- Failure line: `{"ok":false,"url":"…","error":{"message":"…","status":…,"cb_status":…,"original_status":…}}`.
- Text mode with multiple URLs prefixes `=== <url> ===`; failures show `=== <url> === FAILED: <msg>` and the run continues.
- Exit codes: 0 all good, 1 request failed, 2 usage error, 3 token missing.

## Token rules

- Pass `--js` (or use flags that imply JS) when the page needs rendering. `screenshot` forces it.
- **Storage is per token.** An item stored under the JS token is invisible to normal-token lookups. If the crawl summary said `token=js`, pass `--js` to every later `storage` call or you get "Not found".

## Recipes

Read a page:
```bash
crawlclimb markdown https://example.com/article
```

Need selectors or raw markup, without dumping it into the chat:
```bash
crawlclimb crawl https://example.com -o .temp/page.html
grep -o 'href="[^"]*"' .temp/page.html | head -50
```

Visual check:
```bash
crawlclimb screenshot https://example.com     # prints the saved path; then view that file
```

Batch crawl, read later:
```bash
crawlclimb crawl --store --concurrency 8 https://a.com https://b.com https://c.com
crawlclimb storage list --limit 100 --json | jq -r '.rids[]' \
  | crawlclimb storage bulk-get - --as markdown
```

Cleanup (irreversible; this wipes every listed RID, not just the ones you stored, so confirm with the user first):
```bash
crawlclimb storage list --limit 100 --json | jq -r '.rids[]' \
  | crawlclimb storage bulk-delete -
```

## Self-test

When asked to test, verify, or troubleshoot crawlclimb or this skill, run the
prompt in `TEST-PROMPT.md`, installed in this directory next to SKILL.md (or
print it with `crawlclimb skill show TEST-PROMPT.md`). Follow its steps as
written: it costs about ten requests, exercises four sites known for bot
blocking, and deletes only the storage items it creates (one stored page and
one screenshot). Report its final table to the user.

## Pitfalls

- `markdown` truncates at 50000 chars. Use `--max-chars 0` plus `-o file` for the full document, then read it in slices.
- Never print a large HTML body into the conversation. Use `-o` and grep it.
- Scroll sessions expire after 15 s of inactivity. Issue the follow-up `--scroll-id` call immediately.
- Screenshot URLs expire in about 1 hour. Download (the default) instead of relying on `--url-only` later.
- Bulk storage calls cap at 100 RIDs. More than that exits 2. Chunk the list.
- `crawl --store` returns metadata only, never the body. Fetch the body with `storage get --rid <RID> --as markdown`.
- `storage_url` and `screenshot_url` embed the token. Do not paste them into shared documents.
- Every screenshot is kept in the JS token's storage bucket. The output reports `screenshot_rid`; run `crawlclimb storage delete --js <screenshot_rid>` once the file is saved unless the user wants it kept. With `--store` the HTML page is stored too, also under the JS token.
