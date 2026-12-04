package app

// "Replay without network" has to be true for every route, not only for the ones a skip
// list remembers. While saved requests are replayed, every outbound dial is refused: a
// route nobody listed gets an error instead of quietly reaching the internet, and the diff
// shows the difference honestly.

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync/atomic"
	"time"
)

var offlineReplay atomic.Bool

var errOfflineReplay = errors.New("replay: الشبكة مقفولة أثناء إعادة التشغيل")

// offlineDial is the dialer every transport uses, so one flag covers all of them.
func offlineDial(ctx context.Context, network, addr string) (net.Conn, error) {
	if offlineReplay.Load() {
		return nil, errOfflineReplay
	}
	d := &net.Dialer{Timeout: 30 * time.Second}
	return d.DialContext(ctx, network, addr)
}

func init() {
	if tr, ok := http.DefaultTransport.(*http.Transport); ok {
		tr.DialContext = offlineDial
	}
}

// offlineFor marks the process as offline until the returned function is called.
func offlineFor() func() {
	offlineReplay.Store(true)
	return func() { offlineReplay.Store(false) }
}
