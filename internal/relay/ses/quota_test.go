package ses

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/aws/aws-sdk-go-v2/service/sesv2/types"
)

type mockAccount struct {
	max  float64
	sent float64
	err  error
}

func (m *mockAccount) GetAccount(
	_ context.Context,
	_ *sesv2.GetAccountInput,
	_ ...func(*sesv2.Options),
) (*sesv2.GetAccountOutput, error) {
	if m.err != nil {
		return nil, m.err
	}
	return &sesv2.GetAccountOutput{
		SendQuota: &types.SendQuota{
			Max24HourSend:   m.max,
			SentLast24Hours: m.sent,
		},
	}, nil
}

func TestQuotaGuardNilAllows(t *testing.T) {
	var g *QuotaGuard
	if !g.Allow() {
		t.Errorf("nil guard should allow")
	}
}

func TestQuotaGuardBlocksNearCap(t *testing.T) {
	g := NewQuotaGuard(&mockAccount{max: 100, sent: 96}, 0.95, time.Minute)
	g.refresh(context.Background())
	if g.Allow() {
		t.Errorf("expected blocked when usage above threshold")
	}
}

func TestQuotaGuardAllowsUnderThreshold(t *testing.T) {
	g := NewQuotaGuard(&mockAccount{max: 100, sent: 10}, 0.95, time.Minute)
	g.refresh(context.Background())
	if !g.Allow() {
		t.Errorf("expected allowed when usage below threshold")
	}
}

func TestQuotaGuardUnlimitedNeverBlocks(t *testing.T) {
	// Max24HourSend of -1 means the account has no sending cap.
	g := NewQuotaGuard(&mockAccount{max: -1, sent: 1e9}, 0.95, time.Minute)
	g.refresh(context.Background())
	if !g.Allow() {
		t.Errorf("expected allow for unlimited quota")
	}
}

func TestQuotaGuardFailsOpenOnError(t *testing.T) {
	g := NewQuotaGuard(&mockAccount{err: errors.New("api down")}, 0.95, time.Minute)
	g.refresh(context.Background())
	if !g.Allow() {
		t.Errorf("expected fail-open (allow) when GetAccount errors")
	}
}

func TestNewQuotaGuardClampsThreshold(t *testing.T) {
	g := NewQuotaGuard(&mockAccount{}, 5, 0)
	if g.threshold <= 0 || g.threshold > 1 {
		t.Errorf("threshold not clamped: %v", g.threshold)
	}
	if g.interval <= 0 {
		t.Errorf("interval not defaulted: %v", g.interval)
	}
}
