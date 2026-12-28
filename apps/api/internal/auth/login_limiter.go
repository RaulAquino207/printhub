package auth

import (
	"slices"
	"sync"
	"time"
)

const (
	maxWrongPasswords   = 5
	wrongPasswordWindow = time.Minute
)

// LoginLimiter allows few wrong passwords per client in any one-minute window.
// It lives in memory, so a restart forgets everything.
type LoginLimiter struct {
	mu sync.Mutex
	// attempts holds, per client and oldest first, when each attempt that
	// still counts started.
	attempts map[string][]time.Time
}

// NewLoginLimiter returns a LoginLimiter with no attempts.
func NewLoginLimiter() *LoginLimiter {
	return &LoginLimiter{attempts: make(map[string][]time.Time)}
}

// Reserve counts an attempt before its password is checked, so simultaneous
// requests cannot pass the limit together. The caller must call release when
// the password was not wrong. At the limit, release is nil and wait tells how
// long until the next attempt.
func (l *LoginLimiter) Reserve(client string) (release func(), wait time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := time.Now()
	l.forgetOld(now)
	started := l.attempts[client]
	if len(started) >= maxWrongPasswords {
		return nil, started[0].Add(wrongPasswordWindow).Sub(now)
	}
	l.attempts[client] = append(started, now)
	return func() { l.release(client, now) }, 0
}

func (l *LoginLimiter) release(client string, start time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()

	started := l.attempts[client]
	if i := slices.Index(started, start); i >= 0 {
		l.attempts[client] = slices.Delete(started, i, i+1)
	}
}

// forgetOld drops the attempts outside the window, and the clients left with
// none, so the map does not grow forever.
func (l *LoginLimiter) forgetOld(now time.Time) {
	for client, started := range l.attempts {
		started = slices.DeleteFunc(started, func(start time.Time) bool {
			return now.Sub(start) >= wrongPasswordWindow
		})
		if len(started) == 0 {
			delete(l.attempts, client)
			continue
		}
		l.attempts[client] = started
	}
}
