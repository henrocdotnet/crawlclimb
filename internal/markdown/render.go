package markdown

import (
	"fmt"
	"regexp"
	"strings"
)

// excerptLen is the maximum length (in runes) of a generated excerpt.
const excerptLen = 200

// minSentenceEnd is the earliest position at which a "." is accepted as a
// sentence boundary when cutting an excerpt.
const minSentenceEnd = 100

// Markdown syntax strippers, applied in the same order as generateExcerpt in
// utils/markdown.js.
var (
	reHeading    = regexp.MustCompile(`#+\s+`)
	reStrong     = regexp.MustCompile(`\*\*([^*]+)\*\*`)
	reEm         = regexp.MustCompile(`\*([^*]+)\*`)
	reLink       = regexp.MustCompile(`\[([^\]]+)\]\([^)]+\)`)
	reCodeBlock  = regexp.MustCompile("(?s)```.*?```")
	reInlineCode = regexp.MustCompile("`([^`]+)`")
	reWhitespace = regexp.MustCompile(`\s+`)
)

// excerpt builds a plain-text summary: markdown syntax is stripped, the text is
// cut to 200 runes and, when a sentence ends past rune 100, at that sentence.
// Otherwise an ellipsis is appended.
func excerpt(markdown string) string {
	plain := reHeading.ReplaceAllString(markdown, "")
	plain = reStrong.ReplaceAllString(plain, "$1")
	plain = reEm.ReplaceAllString(plain, "$1")
	plain = reLink.ReplaceAllString(plain, "$1")
	plain = reCodeBlock.ReplaceAllString(plain, "")
	plain = reInlineCode.ReplaceAllString(plain, "$1")
	// Deviation from markdown.js: runs of whitespace (including the newlines
	// left behind by stripped code blocks) are collapsed to single spaces, so
	// the excerpt stays a single line inside the "**Summary:**" of Render.
	// The 200-rune window and the sentence cut are applied afterwards, exactly
	// as in the reference implementation.
	plain = strings.TrimSpace(reWhitespace.ReplaceAllString(plain, " "))

	runes := []rune(plain)
	if len(runes) <= excerptLen {
		return plain
	}

	truncated := runes[:excerptLen]
	if last := lastIndexRune(truncated, '.'); last > minSentenceEnd {
		return string(truncated[:last+1])
	}
	return string(truncated) + "..."
}

func lastIndexRune(runes []rune, target rune) int {
	for i := len(runes) - 1; i >= 0; i-- {
		if runes[i] == target {
			return i
		}
	}
	return -1
}

// Truncate cuts s to limit runes (limit <= 0 means unlimited) and appends
// "\n\n[Content truncated: showing N of M characters]", where N and M are rune
// counts. It reports whether anything was cut.
func Truncate(s string, limit int) (string, bool) {
	if limit <= 0 {
		return s, false
	}
	runes := []rune(s)
	if len(runes) <= limit {
		return s, false
	}
	return fmt.Sprintf("%s\n\n[Content truncated: showing %d of %d characters]",
		string(runes[:limit]), limit, len(runes)), true
}

// Render builds the text-mode document
// "# Title\n\n**Summary:** excerpt\n\n<content>", truncating the content to
// maxChars runes (0 = unlimited). The summary line is omitted when the result
// has no excerpt, and the title falls back to "Untitled". It reports whether
// the content was truncated.
func Render(r *Result, maxChars int) (string, bool) {
	if r == nil {
		return "# " + DefaultTitle, false
	}

	title := strings.TrimSpace(r.Title)
	if title == "" {
		title = DefaultTitle
	}

	content, truncated := Truncate(r.Content, maxChars)

	parts := []string{"# " + title}
	if excerpt := strings.TrimSpace(r.Excerpt); excerpt != "" {
		parts = append(parts, "**Summary:** "+excerpt)
	}
	if content != "" {
		parts = append(parts, content)
	}
	return strings.Join(parts, "\n\n"), truncated
}
