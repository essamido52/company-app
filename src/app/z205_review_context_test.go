package app

import (
	"strings"
	"testing"
)

// 205: المراجع بيشوف محتوى الملفات اللي اتكتبت، مش أسماءها بس. الأصغر كامل،
// والكبير أول ٤٠ سطر مع تنبيه إنه ملخص.
func TestZ205ReviewerSeesFileContents(t *testing.T) {
	files := []fileOut{
		{Path: "pyproject.toml", Content: "[project]\nname = \"tiny_lm\"\nversion = \"0.1\"\ndependencies = [\"numpy\"]\n"},
		{Path: "src/tiny_lm/model.py", Content: strings.Repeat("import numpy as np\n", 200)},
	}
	blk := reviewerFilesBlock(files, 2000)
	if !strings.Contains(blk, "pyproject.toml") || !strings.Contains(blk, "dependencies = [\"numpy\"]") {
		t.Fatalf("محتوى ملف الإعداد مش في سياق المراجع: %q", blk[:300])
	}
	if !strings.Contains(blk, "ملخص: أول 40 سطر") {
		t.Fatalf("الملف الكبير مش متلخّص بعلامة واضحة: %q", blk[len(blk)-300:])
	}
	// الملف الكبير ماتحطّش كامل
	if strings.Count(blk, "import numpy as np") > 45 {
		t.Fatalf("الملف الكبير اتحط كامل رغم السقف: %d", strings.Count(blk, "import numpy as np"))
	}
	// ملف صغير جوّه السقف بيتحط كامل، والميزانية الصفرية مابتكسرش حاجة
	if one := reviewerFilesBlock(files[:1], 10000); !strings.Contains(one, "version = \"0.1\"") {
		t.Fatalf("الملف الصغير مش كامل: %q", one)
	}
	if empty := reviewerFilesBlock(nil, 100); empty != "" {
		t.Fatalf("مفيش ملفات وطلع بلوك: %q", empty)
	}
}
