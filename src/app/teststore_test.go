package app

// The project store is a sqlite file. Windows refuses to delete a file another
// handle still holds open, so a test that opens the store and walks away fails
// its own temp-folder cleanup. Every test opens the store through here: the close
// is registered after the temp folder was created, so it runs first.

import "testing"

func openTestStore(t *testing.T, root string) *Memory {
	t.Helper()
	m, err := OpenMemory(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	return m
}

// newTestGateway builds a real gateway and closes everything it opened (background
// writers first, then the sqlite pool) before the temp folder is removed.
func newTestGateway(t *testing.T, root string) (*Gateway, error) {
	t.Helper()
	g, err := newGateway(root)
	if err != nil {
		return g, err
	}
	t.Cleanup(func() { _ = g.Close() })
	// no test may reach the real Pollinations service (it would spend the owner's 100 daily
	// replies); the tests that cover it set their own provider with a fake server
	for i := range g.Providers {
		if g.Providers[i].ID == pollProviderID {
			g.Providers[i].Enabled = false
		}
	}
	return g, nil
}
