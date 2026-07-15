// Package ratelimit provides a simple per-source-IP token-bucket limiter used
// to bound how fast any single client can submit messages.
package ratelimit

import (
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// Limiter enforces a per-IP rate limit. It is safe for concurrent use.
type Limiter struct {
	rate  rate.Limit
	burst int

	mu      sync.Mutex
	clients map[string]*client
}

type client struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

// New returns a Limiter allowing r events per second per IP with the given
// burst. If r <= 0 the limiter is disabled and New returns nil, which Allow
// treats as "always allow".
func New(r float64, burst int) *Limiter {
	if r <= 0 {
		return nil
	}
	if burst < 1 {
		burst = 1
	}
	l := &Limiter{
		rate:    rate.Limit(r),
		burst:   burst,
		clients: make(map[string]*client),
	}
	go l.cleanupLoop()
	return l
}

// Allow reports whether an event from the given IP may proceed now. A nil
// Limiter always allows.
func (l *Limiter) Allow(ip string) bool {
	if l == nil {
		return true
	}
	l.mu.Lock()
	c, ok := l.clients[ip]
	if !ok {
		c = &client{limiter: rate.NewLimiter(l.rate, l.burst)}
		l.clients[ip] = c
	}
	c.lastSeen = time.Now()
	l.mu.Unlock()
	return c.limiter.Allow()
}

// cleanupLoop periodically evicts IPs idle for more than 10 minutes so the map
// does not grow without bound.
func (l *Limiter) cleanupLoop() {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for range ticker.C {
		cutoff := time.Now().Add(-10 * time.Minute)
		l.mu.Lock()
		for ip, c := range l.clients {
			if c.lastSeen.Before(cutoff) {
				delete(l.clients, ip)
			}
		}
		l.mu.Unlock()
	}
}
