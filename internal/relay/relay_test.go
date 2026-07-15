package relay

import (
	"regexp"
	"testing"
)

func derefSlice(in []*string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		out = append(out, *s)
	}
	return out
}

func TestFilterAddressesNoFilters(t *testing.T) {
	allowed, denied, err := FilterAddresses(
		"alice@example.org",
		[]string{"bob@example.org", "carol@example.org"},
		nil,
		nil,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(denied) != 0 {
		t.Errorf("expected no denied recipients, got %v", derefSlice(denied))
	}
	if got := derefSlice(allowed); len(got) != 2 {
		t.Errorf("expected 2 allowed recipients, got %v", got)
	}
}

func TestFilterAddressesDeniedSender(t *testing.T) {
	allowRe := regexp.MustCompile(`@example\.org$`)
	allowed, denied, err := FilterAddresses(
		"mallory@evil.com",
		[]string{"bob@example.org"},
		allowRe,
		nil,
	)
	if err != ErrDeniedSender {
		t.Fatalf("expected ErrDeniedSender, got %v", err)
	}
	if len(allowed) != 0 {
		t.Errorf("expected no allowed recipients, got %v", derefSlice(allowed))
	}
	if len(denied) != 1 {
		t.Errorf("expected all recipients denied, got %v", derefSlice(denied))
	}
}

func TestFilterAddressesDeniedRecipient(t *testing.T) {
	denyRe := regexp.MustCompile(`^admin@`)
	allowed, denied, err := FilterAddresses(
		"alice@example.org",
		[]string{"bob@example.org", "admin@example.org"},
		nil,
		denyRe,
	)
	if err != ErrDeniedRecipients {
		t.Fatalf("expected ErrDeniedRecipients, got %v", err)
	}
	if got := derefSlice(allowed); len(got) != 1 || got[0] != "bob@example.org" {
		t.Errorf("expected only bob allowed, got %v", got)
	}
	if got := derefSlice(denied); len(got) != 1 || got[0] != "admin@example.org" {
		t.Errorf("expected admin denied, got %v", got)
	}
}

func TestFilterAddressesAllowedSenderMatches(t *testing.T) {
	allowRe := regexp.MustCompile(`@example\.org$`)
	allowed, _, err := FilterAddresses(
		"alice@example.org",
		[]string{"bob@example.org"},
		allowRe,
		nil,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(allowed) != 1 {
		t.Errorf("expected 1 allowed recipient, got %v", derefSlice(allowed))
	}
}
