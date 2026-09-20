# crawlclimb self-test prompt

Paste the block below into your chat agent after `crawlclimb install global` or
`crawlclimb install local`. It verifies the binary, the tokens, and the skill
against sites that are notorious for blocking automated fetches. Expect about
ten Crawlbase requests, three of them on the JavaScript token.

Print it any time with `crawlclimb skill show TEST-PROMPT.md`.

---

Use the crawlclimb skill to verify that crawlclimb is installed and working.
Run every step even if an earlier one fails. For each command record the exit
code, the first line of stderr, and a one-line result. Use `--max-chars 400`
on every `markdown` call so nothing large lands in this conversation. Never
run `storage list` piped into `storage delete` or `storage bulk-delete`.

1. Setup. Run `crawlclimb version` and `crawlclimb skill list`. Confirm both
   `CRAWLBASE_TOKEN` and `CRAWLBASE_JS_TOKEN` are set without printing them.

2. Control. `crawlclimb markdown --max-chars 400 https://example.com` must
   exit 0 and start with `# Example Domain`.

3. Anti-bot targets. Crawl each URL with `crawlclimb markdown --max-chars 400
   --json <url>`. Success means `"ok":true` and a `title` that is not a
   challenge page (not "Access Denied", "Just a moment...", "Robot Check",
   "Attention Required", or "Page Not Found"). If a call exits 1 with a
   `cb_status` of 5xx, retry once with `--js`; if it still fails, record the
   `cb_status` and move on.
   - https://www.zillow.com/homes/for_sale/ (HUMAN, formerly PerimeterX)
   - https://www.leboncoin.fr/ (DataDome)
   - https://www.amazon.com/gp/bestsellers/ (Amazon's own bot detection)
   - https://www.g2.com/products/slack/reviews (Cloudflare; the hardest of
     the four, a failure after the `--js` retry is a known outcome and must
     be reported, not hidden)

4. Screenshot. `crawlclimb --json screenshot https://example.com -o <a temp
   directory>` must exit 0 with `"ok":true`. Open the file named in `path`
   and confirm it shows the Example Domain page. The image is also kept in
   the JS token's storage bucket: read `screenshot_rid` from the JSON line
   and run `crawlclimb storage delete --js <screenshot_rid>` so nothing is
   left behind.

5. Storage round trip, deleting only what you create.
   - `crawlclimb --json crawl --store https://example.com` and read `rid`
     from the JSON line.
   - `crawlclimb storage get --rid <rid> --as markdown` must exit 0. If it
     exits 1 with "Not found", wait five seconds and retry once; storage is
     eventually consistent.
   - `crawlclimb storage delete <rid>` must exit 0.
   - `crawlclimb storage get --rid <rid>` must now exit 1.

6. Report. Finish with a table: step, command, exit code, result. Below it,
   state in one sentence whether crawlclimb is usable from this agent, and
   list any target that stayed blocked with its `cb_status`.
