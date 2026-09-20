# Improvements Backlog

Known gaps and judgement calls left open after the initial build. Ordered by value.
Each item names the file to touch and the acceptance criterion.

## Open

### `markdown --raw`
`docs/SPEC.md` originally listed `--raw` (convert the whole body, skip the content-area heuristics). `internal/markdown` has no option for it, so the flag was dropped.
- Add `ExtractOptions{Raw bool}` or an `ExtractRaw` method in `internal/markdown/extractor.go` that skips `cleanDocument`/`selectMain` but keeps script/style removal.
- Bind `--raw` in `internal/cli/markdown.go`; document in README, SKILL.md, SPEC.
- Test: a page whose `main` is empty but `body` has content yields content only with `--raw`.

### `-o dir` slug collisions on query strings
`Slug` (`internal/cli/output.go`) builds file names from host + path, so `?a=1` and `?a=2` overwrite each other under `-o dir` for `crawl` and `markdown`. `screenshot` already uses `writeUnique` with `-N` suffixes.
- Either include a short hash of the query in `Slug`, or route `crawl`/`markdown` directory writes through `writeUnique`.
- Test: two URLs differing only in query produce two files.

### Cloud Storage reads race the write that created them
Crawlbase storage is eventually consistent. Observed live: `screenshot_url` answered HTTP 404 three seconds after the crawl and 200 a minute later, and `storage get --rid` on a RID that `crawl --store` had just returned answered 404 on one run and succeeded on two others. So `crawlclimb screenshot` fails intermittently, and a store-then-read script needs its own retry.
- Retry a 404 for a bounded window on the screenshot download (`internal/cli/screenshot.go`; `internal/imageutil.Download` needs a typed error carrying the status) and, behind a flag such as `storage get --wait 10s`, on storage reads.
- Keep "not found" terminal by default: a retry loop must not turn a genuinely missing RID into a 10 s hang.
- Test: the `e2e` live suite drops its `waitForExit` polling.

### Image decode memory ceiling
`imageutil.FitWithin` decodes the full image before checking dimensions; a huge full-page PNG costs `w*h*4` bytes.
- Call `image.DecodeConfig` first; refuse (or stream-skip) above a ceiling such as 200 megapixels, returning a clear error.
- `Download` has no byte cap; add `io.LimitReader` with a configurable maximum (default 64 MiB).

### Multi-URL emit failure marker
In multi-URL text mode, if the per-item `Emit` fails after the `=== url ===` header was printed, the error goes only to stderr with no `FAILED` marker on stdout (`internal/cli/batch.go`).
- Print `=== url === FAILED: <msg>` on Emit failure as well, or defer the header until Emit succeeds by buffering.

### `APIError` retains the raw cause
`APIError.cause` (`internal/crawlbase/errors.go`) keeps the original `*url.Error`, whose text can contain the token in the URL. Only `Message`/`Error()` are printed today, so nothing leaks, but `%+v` logging of the chain would.
- Wrap the cause with a redacted error type, or drop the raw cause and keep only a redacted string plus the sentinel used for `errors.Is`.

## Nice to have

### Config file
Tokens come only from env or flags. A `~/.config/crawlclimb/config.toml` (or `.env` lookup) would help humans; agents are fine with env.

### Structured retry-after
Honour a `Retry-After` header on 429 instead of pure exponential backoff (`internal/crawlbase/retry.go`).

### Shell completion command
Cobra's completion command is hidden. Expose `crawlclimb completion <shell>` in README once the flag surface stabilises.

### Release pipeline
Add a GitHub Actions workflow (build, vet, lint, test with `-race`) and GoReleaser config for tagged binaries so `go install @latest` is not the only path.

## Resolved during the initial build

- Token leaked into error text on transport/timeout errors (crawl and storage). Fixed with `redactErr`; timeouts are now retried.
- Same-host screenshots in the same second overwrote each other. Fixed with `writeUnique`.
- `--retries 0` silently meant the client default of 3. CLI maps 0 to the client's -1.
- Crawlbase omits the bare `rid` header on `store=true`; RID is now derived from `storage_url`.
- Backoff was unbounded at large `--retries`. Each delay is capped at 60 s.
- Single-URL failure printed the per-URL error and a redundant "1 of 1 URLs failed" line. The summary is now silent for one URL.
- `[class*="ad"]` substring cleaning in the reference stripped `header`, `readme`, `thread`. Replaced with class-token matching.
- Screenshots are kept in the JS token's storage bucket (observed persisting for hours, despite the documented one-hour expiry of `screenshot_url`). `screenshot_rid` is now reported in text and JSON so callers and the self-test prompt can delete the image.
- Screenshots failed against the live API whenever the two tokens differ: Crawlbase stamps the normal token into `screenshot_url` although the image lives in the JS token's storage bucket, so the download answered 404. `Client.screenshotURL` re-points the URL at the token that crawled, for the API host only.
- Live integration tests: `e2e/` with `//go:build live` stores one page, reads it back and deletes only that RID (never list-and-delete), alongside a stub-backed suite that needs no credits.
- `screenshot_url` embeds a live token in the summary line, the `Screenshot URL:` line and the `--json` field. Decision: keep it. The URL must stay usable, and the token only reaches the local transcript. SKILL.md warns against pasting it into shared documents.
