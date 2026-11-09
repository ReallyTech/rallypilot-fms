package api

import (
	"sync"
	"time"
)

const (
	loginMaxFailures = 5
	loginLockout     = 30 * time.Second
	limiterMaxKeys   = 10000
)

// loginLimiter slows password guessing per username and client address. It is
// in memory on purpose: a restart clearing it is harmless on a field network.
type loginLimiter struct {
	mu      sync.Mutex
	now     func() time.Time
	entries map[string]*loginAttempts
}

type loginAttempts struct {
	failures    int
	lockedUntil time.Time
}

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{now: time.Now, entries: map[string]*loginAttempts{}}
}

// retryAfter returns how long key must wait, or zero when it may try now.
func (l *loginLimiter) retryAfter(key string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	entry, ok := l.entries[key]
	if !ok {
		return 0
	}
	return max(entry.lockedUntil.Sub(l.now()), 0)
}

func (l *loginLimiter) recordFailure(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.entries) >= limiterMaxKeys {
		l.prune()
	}
	entry, ok := l.entries[key]
	if !ok {
		entry = &loginAttempts{}
		l.entries[key] = entry
	}
	entry.failures++
	if entry.failures >= loginMaxFailures {
		entry.failures = 0
		entry.lockedUntil = l.now().Add(loginLockout)
	}
}

func (l *loginLimiter) recordSuccess(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, key)
}

// prune bounds memory when many distinct keys are guessed. Dropping unlocked
// entries only resets their failure counts.
func (l *loginLimiter) prune() {
	now := l.now()
	for key, entry := range l.entries {
		if !entry.lockedUntil.After(now) {
			delete(l.entries, key)
		}
	}
}
