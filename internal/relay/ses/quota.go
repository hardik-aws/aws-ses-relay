package ses

import (
	"context"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/sesv2"
)

// GetAccountAPI is the subset of the SES v2 client used to read the account's
// sending quota. It is an interface so tests can substitute a mock.
type GetAccountAPI interface {
	GetAccount(
		ctx context.Context,
		params *sesv2.GetAccountInput,
		optFns ...func(*sesv2.Options),
	) (*sesv2.GetAccountOutput, error)
}

// QuotaGuard tracks the account's 24-hour send quota and blocks relaying once
// usage crosses a configured fraction of the cap. It refreshes periodically in
// the background so the hot path stays lock-light and never calls SES inline.
type QuotaGuard struct {
	api       GetAccountAPI
	threshold float64
	interval  time.Duration

	mu       sync.RWMutex
	blocked  bool
	max      float64
	sent     float64
	lastErr  error
	haveData bool
}

// NewQuotaGuard builds a guard that blocks once SentLast24Hours reaches
// threshold * Max24HourSend. threshold is clamped to (0,1]; interval defaults
// to one minute if non-positive.
func NewQuotaGuard(api GetAccountAPI, threshold float64, interval time.Duration) *QuotaGuard {
	if threshold <= 0 || threshold > 1 {
		threshold = 0.95
	}
	if interval <= 0 {
		interval = time.Minute
	}
	return &QuotaGuard{
		api:       api,
		threshold: threshold,
		interval:  interval,
	}
}

// Allow reports whether a send may proceed under the current quota view. Until
// the first successful refresh it fails open (allows), so a transient SES
// outage does not block all mail.
func (g *QuotaGuard) Allow() bool {
	if g == nil {
		return true
	}
	g.mu.RLock()
	defer g.mu.RUnlock()
	return !g.blocked
}

// Start performs an initial refresh, then refreshes on the configured interval
// until ctx is cancelled.
func (g *QuotaGuard) Start(ctx context.Context) {
	if g == nil {
		return
	}
	g.refresh(ctx)
	ticker := time.NewTicker(g.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			g.refresh(ctx)
		}
	}
}

// refresh queries the account quota and updates the blocked flag. A
// non-positive Max24HourSend is treated as unlimited (never blocked).
func (g *QuotaGuard) refresh(ctx context.Context) {
	cctx, cancel := context.WithTimeout(ctx, defaultSendTimeout)
	defer cancel()
	out, err := g.api.GetAccount(cctx, &sesv2.GetAccountInput{})
	g.mu.Lock()
	defer g.mu.Unlock()
	if err != nil {
		g.lastErr = err
		return
	}
	g.lastErr = nil
	if out.SendQuota == nil {
		g.haveData = true
		g.blocked = false
		return
	}
	g.max = out.SendQuota.Max24HourSend
	g.sent = out.SendQuota.SentLast24Hours
	g.haveData = true
	if g.max <= 0 {
		g.blocked = false
		return
	}
	g.blocked = g.sent >= g.threshold*g.max
}
