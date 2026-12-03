package app

import (
	"strings"
	"testing"
)

func TestStreamCCodeBlocksExtract(t *testing.T) {
	text := "جرب ده:\n\n```go\nfmt.Println(1)\nfmt.Println(2)\n```\n\nوتاني:\n\n~~~bash\necho hi\n~~~\n"
	blocks := scExtractCodeBlocks(text)
	if len(blocks) != 2 {
		t.Fatalf("blocks = %d: %+v", len(blocks), blocks)
	}
	if blocks[0].Lang != "go" || blocks[0].Lines != 2 || !blocks[0].Closed {
		t.Fatalf("first block = %+v", blocks[0])
	}
	if !strings.Contains(blocks[0].Code, "fmt.Println(1)") {
		t.Fatalf("first code = %q", blocks[0].Code)
	}
	if blocks[1].Lang != "bash" || blocks[1].Index != 1 {
		t.Fatalf("second block = %+v", blocks[1])
	}
}

func TestStreamCCodeBlocksUnterminated(t *testing.T) {
	blocks := scExtractCodeBlocks("```js\nlet a = 1\n")
	if len(blocks) != 1 || blocks[0].Closed {
		t.Fatalf("blocks = %+v", blocks)
	}
	if !strings.Contains(blocks[0].Code, "let a = 1") {
		t.Fatalf("code lost: %q", blocks[0].Code)
	}
}

func TestStreamCCodeBlocksNone(t *testing.T) {
	if got := scExtractCodeBlocks("كلام عادي من غير كود"); len(got) != 0 {
		t.Fatalf("blocks = %+v", got)
	}
}
