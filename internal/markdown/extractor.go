package markdown

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/JohannesKaufmann/html-to-markdown/v2/converter"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/base"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/commonmark"
	"github.com/PuerkitoBio/goquery"
	"golang.org/x/net/html"
)

// DefaultTitle is used when a document carries no usable title.
const DefaultTitle = "Untitled"

// Result is the outcome of converting an HTML document into Markdown.
type Result struct {
	Title   string `json:"title"`
	Excerpt string `json:"excerpt,omitempty"`
	Content string `json:"markdown"`
	URL     string `json:"url"`
	Length  int    `json:"length"` // rune count of Content
}

// Extractor turns crawled HTML into readable Markdown. It holds a configured
// HTML-to-Markdown converter and is safe for concurrent use.
type Extractor struct {
	conv *converter.Converter
}

// New returns an Extractor whose converter emits ATX headings, fenced code
// blocks, "*" emphasis, "**" strong text and inline links.
func New() *Extractor {
	conv := converter.NewConverter(
		converter.WithPlugins(
			base.NewBasePlugin(),
			commonmark.NewCommonmarkPlugin(
				commonmark.WithHeadingStyle(commonmark.HeadingStyleATX),
				commonmark.WithCodeBlockFence("```"),
				commonmark.WithEmDelimiter("*"),
				commonmark.WithStrongDelimiter("**"),
				// Anchors whose href is empty or a bare fragment have their href
				// stripped during cleaning; skipping them here renders the link
				// text as plain text (parity with the preserveLinks rule in
				// utils/markdown.js).
				commonmark.WithLinkEmptyHrefBehavior(commonmark.LinkBehaviorSkip),
				commonmark.WithLinkEmptyContentBehavior(commonmark.LinkBehaviorSkip),
			),
		),
	)
	return &Extractor{conv: conv}
}

// blankLines collapses three or more consecutive newlines into a single blank line.
var blankLines = regexp.MustCompile(`\n{3,}`)

// Extract converts html into Markdown, resolving relative URLs against
// sourceURL. It never panics on malformed or empty input: an empty document
// yields a Result with the title "Untitled" and empty content.
func (e *Extractor) Extract(htmlStr, sourceURL string) (res *Result, err error) {
	defer func() {
		if rec := recover(); rec != nil {
			res, err = nil, fmt.Errorf("markdown: failed to extract markdown: %v", rec)
		}
	}()

	doc, err := goquery.NewDocumentFromReader(strings.NewReader(htmlStr))
	if err != nil {
		return nil, fmt.Errorf("markdown: failed to extract markdown: %w", err)
	}

	// The title is read before cleaning, because cleaning drops <head> and may
	// drop an <h1> that lives inside an unwanted element (parity with the JS,
	// which parses the original HTML for the title).
	title := extractTitle(doc)

	cleanDocument(doc, parseBase(sourceURL))

	content := ""
	if node := mainContent(doc); node != nil {
		md, cerr := e.conv.ConvertNode(node)
		if cerr != nil {
			return nil, fmt.Errorf("markdown: failed to extract markdown: %w", cerr)
		}
		content = normalize(string(md))
	}

	return &Result{
		Title:   title,
		Excerpt: excerpt(content),
		Content: content,
		URL:     sourceURL,
		Length:  utf8.RuneCountInString(content),
	}, nil
}

// normalize collapses runs of blank lines and trims surrounding whitespace.
func normalize(s string) string {
	return strings.TrimSpace(blankLines.ReplaceAllString(s, "\n\n"))
}

// extractTitle mirrors extractTitle in utils/markdown.js:
// <title> -> first <h1> -> meta[property="og:title"] -> "Untitled".
func extractTitle(doc *goquery.Document) string {
	if t := strings.TrimSpace(doc.Find("title").First().Text()); t != "" {
		return t
	}
	if t := strings.TrimSpace(doc.Find("h1").First().Text()); t != "" {
		return t
	}
	if c, ok := doc.Find(`meta[property="og:title"]`).First().Attr("content"); ok {
		if t := strings.TrimSpace(c); t != "" {
			return t
		}
	}
	return DefaultTitle
}

// parseBase returns the base URL used to resolve relative links, or nil when
// sourceURL is empty, unparseable or not absolute.
func parseBase(sourceURL string) *url.URL {
	sourceURL = strings.TrimSpace(sourceURL)
	if sourceURL == "" {
		return nil
	}
	u, err := url.Parse(sourceURL)
	if err != nil || !u.IsAbs() || u.Host == "" {
		return nil
	}
	return u
}

// mainContent returns the node to convert, detached from the document so the
// converter only sees the selected subtree.
func mainContent(doc *goquery.Document) *html.Node {
	sel := selectMain(doc)
	if sel == nil || sel.Length() == 0 {
		return nil
	}
	node := sel.Get(0)
	sel.Remove() // detach: the converter must not see surrounding context
	return node
}

func selectMain(doc *goquery.Document) *goquery.Selection {
	for _, selector := range contentSelectors {
		if sel := doc.Find(selector).First(); sel.Length() > 0 {
			return sel
		}
	}
	if sel := doc.Find("body").First(); sel.Length() > 0 {
		return sel
	}
	return doc.Selection
}
