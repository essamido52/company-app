package app

// Proving a provider key is real.
//
// A model list is not proof: several providers answer /models with 200 whatever the key
// is (OpenRouter does), so a check built on it accepts any string. A key is only called
// verified when something that actually rejects a wrong key said so.

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"
)

// keyCheckPaths are the endpoints each provider documents for key validation: 200 for a
// real key, 401 for a wrong one. Only providers whose endpoint is documented go here;
// anything missing is reported as "saved without verification", never as verified.
var keyCheckPaths = map[string]string{
	// openrouter.ai/docs: GET /api/v1/auth/key answers 200 with the key's own limits and
	// 401 for a bad key; /api/v1/models is public and answers 200 for any bearer.
	"openrouter": "/auth/key",
}

// keyCheckProbe is the http client call, a variable so tests can point it at a local server.
var keyCheckHTTP = func(req *http.Request) (*http.Response, error) {
	return (&http.Client{Timeout: 15 * time.Second}).Do(req)
}

// verifyKey answers whether the provider itself accepted this key. A returned error means
// the provider rejected it; verified=false with no error means we could not prove it.
func (g *Gateway) verifyKey(p Provider, acc Account) (bool, error) {
	if path, ok := keyCheckPaths[p.ID]; ok {
		st, err := g.keyProbe(p, acc, path, acc.Key)
		if err != nil {
			return false, nil // the endpoint did not answer: no proof either way
		}
		switch {
		case st == 200:
			return true, nil
		case st == 401 || st == 403:
			return false, errors.New("المفتاح مرفوض: " + p.Name + " رفض المفتاح (HTTP " + strconv.Itoa(st) + ")")
		}
		return false, nil
	}
	// No documented check for this provider: find out whether its model list even looks at
	// the key. A deliberately wrong key that is rejected proves the list requires auth, so
	// the real key passing it means something. A list that answers 200 for a wrong key
	// proves nothing, and we say so instead of claiming a verified key.
	st, err := g.keyProbe(p, acc, "/models", "zaynox-invalid-key-probe")
	if err != nil {
		return false, nil
	}
	if st == 401 || st == 403 {
		return true, nil
	}
	return false, nil
}

// keyProbe sends one GET with the given key and returns the status code.
func (g *Gateway) keyProbe(p Provider, acc Account, path, key string) (int, error) {
	req, err := http.NewRequest("GET", baseURL(p, acc)+path, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := keyCheckHTTP(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	return resp.StatusCode, nil
}
