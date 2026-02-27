package web

import "testing"

func TestStripHTML(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "basic tags",
			in:   "<p>Hello <b>world</b></p>",
			want: "Hello world",
		},
		{
			name: "script removal",
			in:   `<p>Before</p><script type="text/javascript">var x=1;</script><p>After</p>`,
			want: "Before After",
		},
		{
			name: "style removal",
			in:   `<p>Text</p><style>.foo{color:red}</style><p>More</p>`,
			want: "Text More",
		},
		{
			name: "noscript removal",
			in:   `<p>A</p><noscript>Enable JS</noscript><p>B</p>`,
			want: "A B",
		},
		{
			name: "entity decoding",
			in:   `<p>A &amp; B &lt; C &gt; D &quot;E&quot; &#39;F&#39;</p>`,
			want: `A & B < C > D "E" 'F'`,
		},
		{
			name: "whitespace collapse",
			in:   "<p>  lots   of    spaces  </p>",
			want: "lots of spaces",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := stripHTML(tt.in)
			if got != tt.want {
				t.Errorf("stripHTML(%q)\n  got  %q\n  want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestExtractTitle(t *testing.T) {
	html := `<html><head><title>Moon Pay - Web3 Infrastructure</title></head><body></body></html>`
	got := extractTitle(html)
	want := "Moon Pay - Web3 Infrastructure"
	if got != want {
		t.Errorf("extractTitle: got %q, want %q", got, want)
	}
}

func TestExtractTitle_Empty(t *testing.T) {
	got := extractTitle("<html><body>no title here</body></html>")
	if got != "" {
		t.Errorf("expected empty title, got %q", got)
	}
}
