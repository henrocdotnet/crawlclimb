package markdown

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestExcerpt(t *testing.T) {
	long := strings.Repeat("word ", 60) // 300 runes, no sentence end

	tests := []struct {
		name     string
		markdown string
		want     string
	}{
		{
			name:     "empty",
			markdown: "",
			want:     "",
		},
		{
			name:     "short text is returned whole",
			markdown: "Just a short line.",
			want:     "Just a short line.",
		},
		{
			name:     "markdown syntax is stripped",
			markdown: "# Title\n\n**bold** and *italic* and [link](https://example.com) and `code`",
			want:     "Title bold and italic and link and code",
		},
		{
			name:     "fenced code blocks are dropped",
			markdown: "intro\n\n```go\nfmt.Println(1)\n```\n\noutro",
			want:     "intro outro",
		},
		{
			name:     "cut at last sentence past rune 100",
			markdown: strings.Repeat("a", 120) + ". " + strings.Repeat("b", 120),
			want:     strings.Repeat("a", 120) + ".",
		},
		{
			name:     "ellipsis when the only period is too early",
			markdown: strings.Repeat("a", 50) + ". " + strings.Repeat("b", 300),
			want:     (strings.Repeat("a", 50) + ". " + strings.Repeat("b", 300))[:200] + "...",
		},
		{
			name:     "ellipsis when there is no sentence end",
			markdown: long,
			want:     strings.TrimSpace(long)[:200] + "...",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := excerpt(tt.markdown); got != tt.want {
				t.Errorf("excerpt() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestExcerptLengthBound(t *testing.T) {
	got := excerpt(strings.Repeat("héllo ", 100))
	if n := utf8.RuneCountInString(got); n > excerptLen+3 {
		t.Errorf("excerpt length = %d runes, want <= %d", n, excerptLen+3)
	}
	if strings.ContainsAny(got, "\n") {
		t.Errorf("excerpt %q must be a single line", got)
	}
}

func TestTruncate(t *testing.T) {
	tests := []struct {
		name          string
		in            string
		max           int
		want          string
		wantTruncated bool
	}{
		{
			name: "zero max is unlimited",
			in:   "hello world",
			max:  0,
			want: "hello world",
		},
		{
			name: "negative max is unlimited",
			in:   "hello world",
			max:  -5,
			want: "hello world",
		},
		{
			name: "max equal to length",
			in:   "hello",
			max:  5,
			want: "hello",
		},
		{
			name: "max above length",
			in:   "hello",
			max:  50,
			want: "hello",
		},
		{
			name:          "cuts and annotates",
			in:            "hello world",
			max:           5,
			want:          "hello\n\n[Content truncated: showing 5 of 11 characters]",
			wantTruncated: true,
		},
		{
			name:          "counts runes not bytes",
			in:            "héllo wörld",
			max:           6,
			want:          "héllo \n\n[Content truncated: showing 6 of 11 characters]",
			wantTruncated: true,
		},
		{
			name: "multibyte string shorter than max in runes",
			in:   "héllo",
			max:  5,
			want: "héllo",
		},
		{
			name:          "empty suffix boundary",
			in:            "ab",
			max:           1,
			want:          "a\n\n[Content truncated: showing 1 of 2 characters]",
			wantTruncated: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, truncated := Truncate(tt.in, tt.max)
			if got != tt.want {
				t.Errorf("Truncate() = %q, want %q", got, tt.want)
			}
			if truncated != tt.wantTruncated {
				t.Errorf("Truncate() truncated = %v, want %v", truncated, tt.wantTruncated)
			}
		})
	}
}

func TestRender(t *testing.T) {
	tests := []struct {
		name          string
		result        *Result
		maxChars      int
		want          string
		wantTruncated bool
	}{
		{
			name:   "title excerpt and content",
			result: &Result{Title: "T", Excerpt: "E", Content: "C"},
			want:   "# T\n\n**Summary:** E\n\nC",
		},
		{
			name:   "summary omitted without excerpt",
			result: &Result{Title: "T", Content: "C"},
			want:   "# T\n\nC",
		},
		{
			name:   "missing title falls back",
			result: &Result{Title: "  ", Excerpt: "E", Content: "C"},
			want:   "# " + DefaultTitle + "\n\n**Summary:** E\n\nC",
		},
		{
			name:   "empty content leaves no trailing blank lines",
			result: &Result{Title: "T"},
			want:   "# T",
		},
		{
			name:   "nil result",
			result: nil,
			want:   "# " + DefaultTitle,
		},
		{
			name:     "max chars above content length",
			result:   &Result{Title: "T", Content: "C"},
			maxChars: 100,
			want:     "# T\n\nC",
		},
		{
			name:          "content truncated, header untouched",
			result:        &Result{Title: "Long Title Not Counted", Excerpt: "Excerpt Not Counted", Content: "abcdefghij"},
			maxChars:      4,
			want:          "# Long Title Not Counted\n\n**Summary:** Excerpt Not Counted\n\nabcd\n\n[Content truncated: showing 4 of 10 characters]",
			wantTruncated: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, truncated := Render(tt.result, tt.maxChars)
			if got != tt.want {
				t.Errorf("Render() = %q, want %q", got, tt.want)
			}
			if truncated != tt.wantTruncated {
				t.Errorf("Render() truncated = %v, want %v", truncated, tt.wantTruncated)
			}
		})
	}
}

func TestRenderEndToEnd(t *testing.T) {
	html := `<html><head><title>Widget X</title></head><body>
	<nav><a href="/">Home</a></nav>
	<div id="content"><h1>Widget X</h1><p>A <strong>great</strong> widget. Buy it <a href="/buy">here</a>.</p></div>
	<div class="related-products">Other widgets</div>
	</body></html>`

	res := extract(t, html, "https://shop.example.com/p/widget")
	got, truncated := Render(res, 0)

	want := "# Widget X\n\n" +
		"**Summary:** Widget X A great widget. Buy it here.\n\n" +
		"# Widget X\n\nA **great** widget. Buy it [here](https://shop.example.com/buy)."
	if got != want {
		t.Errorf("Render() =\n%q\nwant\n%q", got, want)
	}
	if truncated {
		t.Error("Render() truncated = true, want false")
	}
}
