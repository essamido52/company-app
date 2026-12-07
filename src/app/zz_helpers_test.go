package app

import (
	"os"
	"testing"
)

// mustRead is a tiny helper so wording tests read a file without repeating the error path.
func mustRead(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
