package app

import (
	"fmt"
	"strings"
)

// 180: الموديل ساعات بيكتب أقواس أو علامات اقتباس مش ASCII جوه الكود (زي ⟪ ⟫ أو
// “ ”)، والملف بيترفض بعد الكتابة بحرف واحد غلط، فالنقطة بتخسر محاولة كاملة.
// التنظيف بقى قبل الكتابة، وكل تغيير بيتكتب في اللوج.

// asciiFixMap: الحروف اللي بتتحول، والقيمة اللي بتتحول ليها.
var asciiFixMap = map[rune]string{
	'⟪': "(", '⟫': ")", '⟨': "(", '⟩': ")",
	'«': "\"", '»': "\"",
	'“': "\"", '”': "\"", '„': "\"",
	'‘': "'", '’': "'", '‚': "'",
	'–': "-", '—': "-", '−': "-", '‑': "-",
	'…':      "...",
	'\u00a0': " ", '\u200b': "", '\u200e': "", '\u200f': "", '\ufeff': "",
}

// asciiFix replaces the non-ASCII punctuation in a code file and reports what changed,
// one note per character, so the log says exactly what the model got wrong.
func asciiFix(path, content string) (string, []string) {
	if !isCodeFile(path) || content == "" {
		return content, nil
	}
	var b strings.Builder
	b.Grow(len(content))
	counts := map[rune]int{}
	for _, r := range content {
		if rep, ok := asciiFixMap[r]; ok {
			b.WriteString(rep)
			counts[r]++
			continue
		}
		b.WriteRune(r)
	}
	if len(counts) == 0 {
		return content, nil
	}
	var notes []string
	for _, r := range sortedRunes(counts) {
		notes = append(notes, fmt.Sprintf("%s: U+%04X → %q (%d)", path, r, asciiFixMap[r], counts[r]))
	}
	return b.String(), notes
}

// sortedRunes keeps the notes in a stable order so two runs read the same.
func sortedRunes(m map[rune]int) []rune {
	out := make([]rune, 0, len(m))
	for r := range m {
		out = append(out, r)
	}
	for i := 1; i < len(out); i++ { // small n: insertion sort keeps it dependency-free
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}
