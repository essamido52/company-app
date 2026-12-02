package app

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

func loadMasterKey(p Paths) ([]byte, error) {
	b, err := os.ReadFile(p.MasterKey())
	if err == nil {
		k, derr := hex.DecodeString(string(b))
		if derr == nil && len(k) == 32 {
			return k, nil
		}
		return nil, errors.New("master.key تالف")
	}
	if !os.IsNotExist(err) {
		return nil, err
	}
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(p.MasterKey()), 0o700); err != nil {
		return nil, err
	}
	if err := os.WriteFile(p.MasterKey(), []byte(hex.EncodeToString(k)), 0o600); err != nil {
		return nil, err
	}
	return k, nil
}

func encrypt(key, plain []byte) ([]byte, error) {
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	g, err := cipher.NewGCM(blk)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, g.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return g.Seal(nonce, nonce, plain, nil), nil
}

func decrypt(key, data []byte) ([]byte, error) {
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	g, err := cipher.NewGCM(blk)
	if err != nil {
		return nil, err
	}
	if len(data) < g.NonceSize() {
		return nil, errors.New("ملف الحسابات تالف")
	}
	return g.Open(nil, data[:g.NonceSize()], data[g.NonceSize():], nil)
}

func (g *Gateway) saveAccounts() error {
	k, err := loadMasterKey(g.P)
	if err != nil {
		return err
	}
	b, _ := json.Marshal(g.Accounts)
	enc, err := encrypt(k, b)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(g.P.Config(), 0o755); err != nil {
		return err
	}
	tmp := g.P.Accounts() + ".tmp"
	if err := os.WriteFile(tmp, enc, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, g.P.Accounts())
}

func (g *Gateway) loadAccounts() error {
	b, err := os.ReadFile(g.P.Accounts())
	if os.IsNotExist(err) {
		g.Accounts = nil
		return nil
	}
	if err != nil {
		return err
	}
	k, err := loadMasterKey(g.P)
	if err != nil {
		return err
	}
	plain, err := decrypt(k, b)
	if err != nil {
		return err
	}
	return json.Unmarshal(plain, &g.Accounts)
}
