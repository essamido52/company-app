package app

// تخزين مفاتيح قنوات التسويق: الملف بيتكتب مشفّر (DPAPI على ويندوز) في مجلد
// بيانات البرنامج، ومفيش أي مفتاح بيترجع للواجهة تاني — الواجهة بتعرف بس إنه محفوظ.

import (
	"encoding/json"
	"os"
	"path/filepath"
)

type mcStored map[string]map[string]string

func mcStorePath() string {
	home := os.Getenv("COMPANYAPP_HOME")
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	return filepath.Join(home, "mkt_channels.enc")
}

func mcLoadStored() (mcStored, error) {
	raw, err := os.ReadFile(mcStorePath())
	if err != nil {
		if os.IsNotExist(err) {
			return mcStored{}, nil
		}
		return nil, err
	}
	plain, err := mcUnprotect(raw)
	if err != nil {
		return nil, err
	}
	var st mcStored
	if err := json.Unmarshal(plain, &st); err != nil {
		return nil, err
	}
	return st, nil
}

func mcSaveStored(st mcStored) error {
	plain, err := json.Marshal(st)
	if err != nil {
		return err
	}
	enc, err := mcProtect(plain)
	if err != nil {
		return err
	}
	p := mcStorePath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return os.WriteFile(p, enc, 0o600)
}

// mcStoredCreds بيرجّع بيانات القناة المحفوظة (أو فاضية لو مفيش).
func mcStoredCreds(ch string) mcCreds {
	st, err := mcLoadStored()
	if err != nil {
		return mcCreds{}
	}
	m := st[ch]
	return mcCreds{
		AccessToken: m["access_token"],
		PageID:      m["page_id"],
		IGUserID:    m["ig_user_id"],
		BotToken:    m["bot_token"],
		ChatID:      m["chat_id"],
	}
}
