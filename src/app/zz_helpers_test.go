package app

import (
	"os"
	"testing"
)

// mustRead is a tiny helper so wording tests read a file without repeating the error path.
// z235: النص بيرجع موحّد النهايات، عشان أي تست بيقارن سطور يعدي على ويندوز (CRLF) زي لينكس.
func mustRead(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return normalizeRepoText(string(b))
}
