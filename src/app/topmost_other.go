//go:build !windows

package app

import "errors"

const windowTopmostSupported = false

func setWindowTopmost(on bool) (int, error) {
	return 0, errors.New("تثبيت النافذة فوق كل النوافذ متاح على ويندوز بس")
}
