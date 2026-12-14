package account

import (
	"sync"
	"time"
)

const (
	maxLoginAttempts = 10
	attemptWindow    = 15 * time.Minute
)

// loginLimiter counts sign-in attempts per key within a fixed time window.
type loginLimiter struct {
	mu        sync.Mutex
	windowEnd time.Time
	attempts  map[string]int
}

// allow records an attempt and reports whether it may go ahead.
func (l *loginLimiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	if now := time.Now(); now.After(l.windowEnd) {
		l.windowEnd = now.Add(attemptWindow)
		l.attempts = map[string]int{}
	}
	l.attempts[key]++
	return l.attempts[key] <= maxLoginAttempts
}

// reset forgets the attempts after a successful sign-in.
func (l *loginLimiter) reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.attempts, key)
}
