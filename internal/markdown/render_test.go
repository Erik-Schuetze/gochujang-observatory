package markdown

import (
	"os"
	"strings"
	"testing"
)

func TestRenderEpisodeSummary(t *testing.T) {
	b, err := os.ReadFile("testdata/episode-summary.txt")
	if err != nil {
		t.Fatal(err)
	}
	out := string(New().Render(string(b)))
	if out == "" || !strings.Contains(out, "<p>") {
		t.Fatalf("unexpected render: %q", out)
	}
}

func TestSanitizesDangerousMarkup(t *testing.T) {
	src := `hello <script>alert(1)</script> world

<img src=x onerror=alert(2)>

[bad](javascript:alert(3)) and [data](data:text/html,<script>alert(4)</script>) and [ok](https://example.com/x)

<span style="color:red">styled</span>`
	out := string(New().Render(src))
	for _, forbidden := range []string{"<script", "<img", `href="javascript:`, `href="data:`, "<iframe", ` style="`} {
		if strings.Contains(strings.ToLower(out), forbidden) {
			t.Errorf("unsafe markup survived: %q in %q", forbidden, out)
		}
	}
	if !strings.Contains(out, `href="https://example.com/x"`) {
		t.Errorf("safe link was lost: %q", out)
	}
	if !strings.Contains(out, "raw-html") {
		t.Errorf("raw HTML was not rendered inertly: %q", out)
	}
}

func TestRendersTablesAndCode(t *testing.T) {
	src := "| a | b |\n|---|---|\n| 1 | 2 |\n\n```go\npackage main\n```\n\nA footnote.[^1]\n\n[^1]: Note."
	out := string(New().Render(src))
	for _, want := range []string{"<table>", "<th>a</th>", "chroma", "package"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %q", want, out)
		}
	}
}

func TestSnippetMarksOnlyBracketSpans(t *testing.T) {
	out := string(Snippet("text [linearity] and <b>not html</b>"))
	if !strings.Contains(out, "<mark>linearity</mark>") {
		t.Errorf("missing mark: %q", out)
	}
	if strings.Contains(out, "<b>") {
		t.Errorf("unescaped HTML: %q", out)
	}
}
