package httpapi

import (
	"sync"
	"time"
)

// failureLimiter counts failed attempts per key (an IP or a username) in a
// fixed time window. After max failures the key is blocked until the window
// ends. It lives in memory, which suits a single server; counts reset on restart.
type failureLimiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	now    func() time.Time
	keys   map[string]*window
}

type window struct {
	failures int
	resetAt  time.Time
}

func newFailureLimiter(max int, per time.Duration) *failureLimiter {
	return &failureLimiter{max: max, window: per, now: time.Now, keys: make(map[string]*window)}
}

// Blocked reports whether key has used up its failures for this window.
func (l *failureLimiter) Blocked(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	w, ok := l.keys[key]
	if !ok || l.now().After(w.resetAt) {
		return false
	}
	return w.failures >= l.max
}

// Fail records one failed attempt for key.
func (l *failureLimiter) Fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	w, ok := l.keys[key]
	if !ok || now.After(w.resetAt) {
		w = &window{resetAt: now.Add(l.window)}
		l.keys[key] = w
	}
	w.failures++
	// Keep memory bounded if someone sprays many keys.
	if len(l.keys) > 10_000 {
		for k, v := range l.keys {
			if now.After(v.resetAt) {
				delete(l.keys, k)
			}
		}
	}
}

// Reset forgets key's failures, e.g. after a successful login.
func (l *failureLimiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.keys, key)
}
