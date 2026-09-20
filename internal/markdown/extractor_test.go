package markdown

import (
	"strings"
	"testing"
)

func extract(t *testing.T, html, sourceURL string) *Result {
	t.Helper()
	res, err := New().Extract(html, sourceURL)
	if err != nil {
		t.Fatalf("Extract() error = %v", err)
	}
	if res == nil {
		t.Fatal("Extract() returned nil result")
	}
	return res
}

func TestExtractTitle(t *testing.T) {
	tests := []struct {
		name string
		html string
		want string
	}{
		{
			name: "title tag wins",
			html: `<html><head><title>From Title</title><meta property="og:title" content="From OG"></head><body><h1>From H1</h1></body></html>`,
			want: "From Title",
		},
		{
			name: "first h1 when title missing",
			html: `<html><body><h1> From H1 </h1><h1>Second</h1></body></html>`,
			want: "From H1",
		},
		{
			name: "h1 inside removed element still counts",
			html: `<html><body><header><h1>From Header H1</h1></header><p>text</p></body></html>`,
			want: "From Header H1",
		},
		{
			name: "og:title when title and h1 blank",
			html: `<html><head><title>   </title><meta property="og:title" content=" From OG "></head><body></body></html>`,
			want: "From OG",
		},
		{
			name: "default when nothing usable",
			html: `<html><head><meta property="og:title" content="  "></head><body><p>hi</p></body></html>`,
			want: DefaultTitle,
		},
		{
			name: "default for empty document",
			html: ``,
			want: DefaultTitle,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := extract(t, tt.html, "").Title; got != tt.want {
				t.Errorf("Title = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestExtractRemovesUnwantedElements(t *testing.T) {
	tests := []struct {
		name    string
		html    string
		keep    []string
		removed []string
	}{
		{
			name:    "script style noscript content dropped",
			html:    `<body><p>keep</p><script>var gone = 1;</script><style>.gone{color:red}</style><noscript>gone</noscript></body>`,
			keep:    []string{"keep"},
			removed: []string{"var gone", "color:red", "gone"},
		},
		{
			name:    "structural boilerplate tags",
			html:    `<body><nav>navgone</nav><header>headgone</header><footer>footgone</footer><aside>asidegone</aside><p>keep</p></body>`,
			keep:    []string{"keep"},
			removed: []string{"navgone", "headgone", "footgone", "asidegone"},
		},
		{
			name:    "class selector list",
			html:    `<body><div class="sidebar">sidegone</div><div class="navigation">navclassgone</div><div class="menu">menugone</div><div class="breadcrumb">crumbgone</div><div class="pagination">pagegone</div><div class="social">socialgone</div><div class="share">sharegone</div><div class="newsletter">newsgone</div><p>keep</p></body>`,
			keep:    []string{"keep"},
			removed: []string{"sidegone", "navclassgone", "menugone", "crumbgone", "pagegone", "socialgone", "sharegone", "newsgone"},
		},
		{
			name:    "id selectors",
			html:    `<body><div id="reviews">revgone</div><div id="comments">comgone</div><p>keep</p></body>`,
			keep:    []string{"keep"},
			removed: []string{"revgone", "comgone"},
		},
		{
			name:    "word list matched on class tokens",
			html:    `<body><div class="ad">a1</div><div class="ads">a2</div><div class="ad-slot">a3</div><div class="advertisement">a4</div><div class="banner-top">a5</div><div class="promo_box">a6</div><div class="product-carousel">a7</div><div class="image slider">a8</div><div class="user-reviews">a9</div><div class="comment-list">a10</div><div class="related-products">a11</div><div class="recommendations">a12</div><div class="suggestions">a13</div><p>keep</p></body>`,
			keep:    []string{"keep"},
			removed: []string{"a1", "a2", "a3", "a4", "a5", "a6", "a7", "a8", "a9", "a10", "a11", "a12", "a13"},
		},
		{
			name: "substring lookalikes survive token matching",
			html: `<body><div class="site-header readme">k1</div><div class="thread">k2</div><div class="padding">k3</div><div class="download">k4</div><div class="unrelated-note">k5</div><div class="shadow">k6</div></body>`,
			keep: []string{"k1", "k2", "k3", "k4", "k5", "k6"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := extract(t, tt.html, "").Content
			for _, want := range tt.keep {
				if !strings.Contains(got, want) {
					t.Errorf("content %q does not contain %q", got, want)
				}
			}
			for _, gone := range tt.removed {
				if strings.Contains(got, gone) {
					t.Errorf("content %q still contains %q", got, gone)
				}
			}
		})
	}
}

func TestIsUnwantedClass(t *testing.T) {
	tests := []struct {
		class string
		want  bool
	}{
		{"ad", true},
		{"ads", true},
		{"ad-slot", true},
		{"slot_ad", true},
		{"advertisement", true},
		{"banners", true},
		{"promo", true},
		{"carousel-inner", true},
		{"slider", true},
		{"reviews", true},
		{"commenting", true},
		{"related", true},
		{"recommended-for-you", true},
		{"suggestions", true},
		{"sidebar", true},
		{"box AD", true},
		{"card product-comments", true},
		{"header", false},
		{"site-header readme", false},
		{"thread", false},
		{"padding", false},
		{"shadow", false},
		{"download", false},
		{"unrelated-note", false},
		{"broadcast", false},
		{"", false},
	}

	for _, tt := range tests {
		t.Run(tt.class, func(t *testing.T) {
			if got := isUnwantedClass(tt.class); got != tt.want {
				t.Errorf("isUnwantedClass(%q) = %v, want %v", tt.class, got, tt.want)
			}
		})
	}
}

func TestExtractMainContentSelection(t *testing.T) {
	tests := []struct {
		name string
		html string
		want string
		miss string
	}{
		{
			name: "#main-content has highest priority",
			html: `<body><div id="main-content">first</div><div id="content">second</div><main>third</main></body>`,
			want: "first",
			miss: "second",
		},
		{
			name: "#content before .main-content",
			html: `<body><div class="main-content">second</div><div id="content">first</div></body>`,
			want: "first",
			miss: "second",
		},
		{
			name: ".content before .product-info",
			html: `<body><div class="product-info">second</div><div class="content">first</div></body>`,
			want: "first",
			miss: "second",
		},
		{
			name: "main before article",
			html: `<body><article>second</article><main>first</main></body>`,
			want: "first",
			miss: "second",
		},
		{
			name: "article before .post",
			html: `<body><div class="post">second</div><article>first</article></body>`,
			want: "first",
			miss: "second",
		},
		{
			name: ".entry before #main",
			html: `<body><div id="main">second</div><div class="entry">first</div></body>`,
			want: "first",
			miss: "second",
		},
		{
			name: "body fallback keeps everything",
			html: `<body><div>first</div><div>second</div></body>`,
			want: "first",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := extract(t, tt.html, "").Content
			if !strings.Contains(got, tt.want) {
				t.Errorf("content %q does not contain %q", got, tt.want)
			}
			if tt.miss != "" && strings.Contains(got, tt.miss) {
				t.Errorf("content %q should not contain %q", got, tt.miss)
			}
		})
	}
}

func TestExtractLinksAndURLs(t *testing.T) {
	tests := []struct {
		name      string
		html      string
		sourceURL string
		want      string
	}{
		{
			name: "absolute link kept inline",
			html: `<body><p><a href="https://example.org/x">text</a></p></body>`,
			want: "[text](https://example.org/x)",
		},
		{
			name: "fragment link becomes plain text",
			html: `<body><p><a href="#section">text</a></p></body>`,
			want: "text",
		},
		{
			name: "bare hash link becomes plain text",
			html: `<body><p><a href="#">text</a></p></body>`,
			want: "text",
		},
		{
			name: "empty href becomes plain text",
			html: `<body><p><a href="">text</a></p></body>`,
			want: "text",
		},
		{
			name: "whitespace href becomes plain text",
			html: `<body><p><a href="   ">text</a></p></body>`,
			want: "text",
		},
		{
			name:      "relative href resolved against source url",
			html:      `<body><p><a href="docs/manual">text</a></p></body>`,
			sourceURL: "https://example.com/products/widget",
			want:      "[text](https://example.com/products/docs/manual)",
		},
		{
			name:      "root relative href resolved",
			html:      `<body><p><a href="/help">text</a></p></body>`,
			sourceURL: "https://example.com/products/widget",
			want:      "[text](https://example.com/help)",
		},
		{
			name:      "protocol relative href resolved",
			html:      `<body><p><a href="//cdn.example.net/a">text</a></p></body>`,
			sourceURL: "https://example.com/",
			want:      "[text](https://cdn.example.net/a)",
		},
		{
			name:      "relative image src resolved",
			html:      `<body><p><img src="img/a.png" alt="pic"></p></body>`,
			sourceURL: "https://example.com/products/widget",
			want:      "![pic](https://example.com/products/img/a.png)",
		},
		{
			name:      "relative href kept when source url is unusable",
			html:      `<body><p><a href="/help">text</a></p></body>`,
			sourceURL: "not a url",
			want:      "[text](/help)",
		},
		{
			name:      "mailto link untouched",
			html:      `<body><p><a href="mailto:a@b.com">text</a></p></body>`,
			sourceURL: "https://example.com/",
			want:      "[text](mailto:a@b.com)",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := extract(t, tt.html, tt.sourceURL).Content
			if !strings.Contains(got, tt.want) {
				t.Errorf("content = %q, want it to contain %q", got, tt.want)
			}
			if strings.HasPrefix(tt.want, "text") && strings.Contains(got, "[text](") {
				t.Errorf("content = %q, want plain text link", got)
			}
		})
	}
}

func TestExtractFormatting(t *testing.T) {
	html := `<body><h2>Heading</h2><p><strong>bold</strong> and <em>italic</em></p><pre><code>go test ./...</code></pre></body>`
	got := extract(t, html, "").Content

	for _, want := range []string{"## Heading", "**bold**", "*italic*", "```", "go test ./..."} {
		if !strings.Contains(got, want) {
			t.Errorf("content = %q, want it to contain %q", got, want)
		}
	}
}

func TestExtractCollapsesBlankLines(t *testing.T) {
	html := `<body><p>one</p><div><div><div><br><br><br><br></div></div></div><p>two</p></body>`
	got := extract(t, html, "").Content

	if strings.Contains(got, "\n\n\n") {
		t.Errorf("content = %q, want at most one blank line between blocks", got)
	}
	if strings.HasPrefix(got, "\n") || strings.HasSuffix(got, "\n") {
		t.Errorf("content = %q, want it trimmed", got)
	}
}

func TestExtractResultFields(t *testing.T) {
	res := extract(t, `<html><head><title>T</title></head><body><p>héllo</p></body></html>`, "https://example.com/p")

	if res.URL != "https://example.com/p" {
		t.Errorf("URL = %q", res.URL)
	}
	if res.Content != "héllo" {
		t.Errorf("Content = %q", res.Content)
	}
	if res.Length != 5 {
		t.Errorf("Length = %d, want 5 (rune count)", res.Length)
	}
	if res.Excerpt != "héllo" {
		t.Errorf("Excerpt = %q", res.Excerpt)
	}
}

func TestExtractMalformedInput(t *testing.T) {
	tests := []struct {
		name string
		html string
	}{
		{"empty", ""},
		{"whitespace", "   \n\t "},
		{"plain text", "just some text"},
		{"unclosed tags", "<html><body><p>unclosed <b>bold"},
		{"stray close tags", "</div></p><p>ok</b>"},
		{"nul bytes", "<body><p>a\x00b</p></body>"},
		{"broken attributes", `<body><a href=<<>>>x</a><div class=>y</div></body>`},
		{"only doctype", "<!doctype html>"},
		{"deep nesting", strings.Repeat("<div>", 200) + "deep" + strings.Repeat("</div>", 200)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, err := New().Extract(tt.html, "https://example.com")
			if err != nil {
				t.Fatalf("Extract() error = %v", err)
			}
			if res.Title == "" {
				t.Error("Title must never be empty")
			}
		})
	}
}

func TestExtractEmptyDocument(t *testing.T) {
	res := extract(t, "", "")

	if res.Title != DefaultTitle {
		t.Errorf("Title = %q, want %q", res.Title, DefaultTitle)
	}
	if res.Content != "" || res.Excerpt != "" || res.Length != 0 {
		t.Errorf("got %+v, want empty content", res)
	}
}

func TestExtractorReuse(t *testing.T) {
	e := New()
	for i := 0; i < 3; i++ {
		res, err := e.Extract(`<html><head><title>T</title></head><body><p>a</p></body></html>`, "https://example.com")
		if err != nil {
			t.Fatalf("Extract() error = %v", err)
		}
		if res.Content != "a" {
			t.Fatalf("Content = %q, want %q", res.Content, "a")
		}
	}
}

func TestExtractorConcurrent(t *testing.T) {
	e := New()
	const n = 16
	errs := make(chan error, n)

	for i := 0; i < n; i++ {
		go func() {
			res, err := e.Extract(`<html><head><title>T</title></head><body><main><p>x <a href="/y">y</a></p></main></body></html>`, "https://example.com/a/b")
			if err != nil {
				errs <- err
				return
			}
			if res.Content != "x [y](https://example.com/y)" {
				t.Errorf("Content = %q", res.Content)
			}
			errs <- nil
		}()
	}
	for i := 0; i < n; i++ {
		if err := <-errs; err != nil {
			t.Fatalf("Extract() error = %v", err)
		}
	}
}
