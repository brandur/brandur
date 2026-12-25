package main

import "testing"

func TestHTMLToText(t *testing.T) {
	for input, expected := range map[string]string{
		"<p>See <a href=\"/x\">this</a>, it&rsquo;s good.</p>\n<ul>\n<li>One</li>\n</ul>":   "See this, it’s good. One",
		"<a href=\"/x.png\">\n    <img src=\"/x.png\"\n        srcset=\"/x.png 2x\">\n</a>": "",
	} {
		if actual := htmlToText(input); actual != expected {
			t.Errorf("htmlToText(%q) = %q; expected %q", input, actual, expected)
		}
	}
}

func TestMarkdownEscape(t *testing.T) {
	if actual, expected := markdownEscape("ESC[?2026h] a_b *c* `d` \\"), "ESC\\[?2026h\\] a\\_b \\*c\\* \\`d\\` \\\\"; actual != expected {
		t.Errorf("got %q; expected %q", actual, expected)
	}
}

func TestTruncate(t *testing.T) {
	for _, tt := range []struct {
		input     string
		maxLength int
		expected  string
	}{
		{"short", 10, "short"},
		{"exactly", 7, "exactly"},
		{"one two three", 9, "one two…"},
		{"one two three", 7, "one two…"},
		{"one, two", 5, "one…"},
		{"unbroken", 4, "unbr…"},
		{"ééééé", 3, "ééé…"},
	} {
		if actual := truncate(tt.input, tt.maxLength); actual != tt.expected {
			t.Errorf("truncate(%q, %d) = %q; expected %q", tt.input, tt.maxLength, actual, tt.expected)
		}
	}
}
