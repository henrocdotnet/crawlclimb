package markdown

import (
	"net/url"
	"strings"

	"github.com/PuerkitoBio/goquery"
)

// unwantedTags are removed wholesale, together with their content
// (script/style/noscript never reach the converter).
var unwantedTags = []string{
	"script", "style", "noscript", "nav", "header", "footer", "aside",
}

// unwantedIDs mirrors the "#reviews"/"#comments" selectors of markdown.js.
var unwantedIDs = []string{"reviews", "comments"}

// unwantedClasses mirrors the ".class" selectors of markdown.js. An element is
// removed when one of its class tokens equals one of these names.
var unwantedClasses = map[string]struct{}{
	"navigation": {}, "sidebar": {}, "menu": {},
	"ad": {}, "advertisement": {}, "banner": {}, "promo": {},
	"reviews": {}, "review": {}, "comments": {}, "comment": {},
	"related": {}, "recommendations": {}, "suggestions": {},
	"carousel": {}, "slider": {},
	"breadcrumb": {}, "pagination": {},
	"social": {}, "share": {}, "newsletter": {},
}

// The reference implementation uses substring selectors such as
// [class*="ad"], [class*="related"] and [class*="comment"]. Raw substring
// matching is far too greedy: [class*="ad"] deletes every element classed
// "header", "readme", "breadcrumb", "shadow" or "padding", and
// [class*="related"] would also hit "unrelated-note". We therefore match class
// *tokens* instead: the class attribute is split on whitespace and each token
// (plus each of its "-"/"_" separated segments) is compared against the word
// list below - exact match for the short, ambiguous words, prefix match for the
// rest (so "advertisement", "banners", "reviews" and "commenting" still go).
var unwantedWords = map[string]struct{}{"ad": {}, "ads": {}}

var unwantedWordPrefixes = []string{
	"advert", "banner", "promo", "carousel", "slider",
	"review", "comment", "related", "recommend", "suggestion",
}

// contentSelectors is the main-content priority list of markdown.js.
var contentSelectors = []string{
	"#main-content",
	"#content",
	".main-content",
	".content",
	".product-info",
	".product-details",
	".product-description",
	"main",
	"article",
	".post",
	".entry",
	"#main",
}

// cleanDocument strips boilerplate from doc and rewrites its URLs. When base is
// non-nil, relative href/src attributes are resolved against it.
func cleanDocument(doc *goquery.Document, base *url.URL) {
	doc.Find(strings.Join(unwantedTags, ", ")).Remove()

	for _, id := range unwantedIDs {
		doc.Find("#" + id).Remove()
	}

	doc.Find("[class]").FilterFunction(func(_ int, s *goquery.Selection) bool {
		class, _ := s.Attr("class")
		return isUnwantedClass(class)
	}).Remove()

	rewriteURLs(doc, base)
}

// isUnwantedClass reports whether a class attribute marks its element as
// boilerplate. See the comment on unwantedWords for why tokens - not raw
// substrings - are matched.
func isUnwantedClass(class string) bool {
	for _, token := range strings.Fields(class) {
		token = strings.ToLower(token)
		if _, ok := unwantedClasses[token]; ok {
			return true
		}
		if isUnwantedWord(token) {
			return true
		}
		for _, segment := range strings.FieldsFunc(token, func(r rune) bool {
			return r == '-' || r == '_'
		}) {
			if isUnwantedWord(segment) {
				return true
			}
		}
	}
	return false
}

func isUnwantedWord(word string) bool {
	if _, ok := unwantedWords[word]; ok {
		return true
	}
	for _, prefix := range unwantedWordPrefixes {
		if strings.HasPrefix(word, prefix) {
			return true
		}
	}
	return false
}

// rewriteURLs resolves relative href/src attributes against base and strips the
// href of anchors that point nowhere (empty or bare "#fragment"), so the
// converter renders their text as plain text.
func rewriteURLs(doc *goquery.Document, base *url.URL) {
	doc.Find("a[href]").Each(func(_ int, s *goquery.Selection) {
		href, _ := s.Attr("href")
		href = strings.TrimSpace(href)
		if href == "" || strings.HasPrefix(href, "#") {
			s.RemoveAttr("href")
			return
		}
		s.SetAttr("href", resolve(base, href))
	})

	doc.Find("[src]").Each(func(_ int, s *goquery.Selection) {
		src, _ := s.Attr("src")
		src = strings.TrimSpace(src)
		if src == "" {
			return
		}
		s.SetAttr("src", resolve(base, src))
	})
}

// resolve makes ref absolute against base. Unparseable references and
// references without a base are returned unchanged.
func resolve(base *url.URL, ref string) string {
	if base == nil {
		return ref
	}
	u, err := url.Parse(ref)
	if err != nil || u.IsAbs() {
		return ref
	}
	// Protocol-relative references ("//host/x") gain the base scheme here.
	return base.ResolveReference(u).String()
}
