package app

import (
	"strings"
	"testing"
)

func TestStreamCMarkdownEscapesHTML(t *testing.T) {
	out := scRenderMarkdown("مرحبا <script>alert(1)</script>")
	if strings.Contains(out, "<script>") {
		t.Fatalf("script tag survived: %s", out)
	}
	if !strings.Contains(out, "&lt;script&gt;") {
		t.Fatalf("markup not escaped: %s", out)
	}
}

func TestStreamCMarkdownBlocks(t *testing.T) {
	md := "# عنوان\n\nنص عادي فيه **عريض** و `كود`.\n\n- أول\n- تاني\n\n```go\nfmt.Println(\"<hi>\")\n```\n"
	out := scRenderMarkdown(md)
	for _, want := range []string{"<h1>عنوان</h1>", "<strong>عريض</strong>", "<code>كود</code>", "<ul>", "<li>أول</li>", `<code class="lang-go">`, "&lt;hi&gt;"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
}

func TestStreamCMarkdownDirection(t *testing.T) {
	if !scIsRTL("ده كلام عربي عادي") {
		t.Fatal("arabic text should be rtl")
	}
	if scIsRTL("this is english text") {
		t.Fatal("english text should not be rtl")
	}
	doc := scRenderMarkdownDocument("مرحبا بالعالم")
	if !strings.Contains(doc, `dir="rtl"`) {
		t.Fatalf("document missing rtl: %s", doc)
	}
}

func TestStreamCMarkdownUnsafeLink(t *testing.T) {
	out := scRenderMarkdown("[اضغط](javascript:alert(1))")
	if strings.Contains(out, "javascript:") {
		t.Fatalf("unsafe link survived: %s", out)
	}
	out = scRenderMarkdown("[موقع](https://example.com)")
	if !strings.Contains(out, `href="https://example.com"`) {
		t.Fatalf("safe link missing: %s", out)
	}
}
