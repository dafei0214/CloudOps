package auth

import (
	"sync"
	"time"
)

// FailLimiter blocks a key (client IP) after too many failures in a window.
type FailLimiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	hits   map[string][]time.Time
}

func NewFailLimiter(max int, window time.Duration) *FailLimiter {
	l := &FailLimiter{max: max, window: window, hits: map[string][]time.Time{}}
	go func() {
		for range time.Tick(window) {
			l.mu.Lock()
			for k := range l.hits {
				l.prune(k)
			}
			l.mu.Unlock()
		}
	}()
	return l
}

func (l *FailLimiter) prune(k string) {
	cut := time.Now().Add(-l.window)
	h := l.hits[k]
	i := 0
	for i < len(h) && h[i].Before(cut) {
		i++
	}
	if i == len(h) {
		delete(l.hits, k)
	} else {
		l.hits[k] = h[i:]
	}
}

// Blocked reports whether k has reached the failure limit.
func (l *FailLimiter) Blocked(k string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.prune(k)
	return len(l.hits[k]) >= l.max
}

func (l *FailLimiter) Fail(k string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.hits[k] = append(l.hits[k], time.Now())
}

func (l *FailLimiter) Reset(k string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.hits, k)
}
