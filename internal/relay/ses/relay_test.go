package ses

import (
	"context"
	"errors"
	"net"
	"regexp"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/sesv2"
)

// mockSES records the last SendEmail input and returns a configurable error.
type mockSES struct {
	lastInput *sesv2.SendEmailInput
	callCount int
	err       error
	msgID     string
}

func (m *mockSES) SendEmail(
	_ context.Context,
	params *sesv2.SendEmailInput,
	_ ...func(*sesv2.Options),
) (*sesv2.SendEmailOutput, error) {
	m.callCount++
	m.lastInput = params
	if m.err != nil {
		return nil, m.err
	}
	id := m.msgID
	return &sesv2.SendEmailOutput{MessageId: &id}, nil
}

func origin() net.Addr {
	return &net.TCPAddr{IP: net.ParseIP("10.0.0.5"), Port: 5000}
}

func TestSendDeliversToAllowedRecipients(t *testing.T) {
	mock := &mockSES{msgID: "msg-123"}
	client := NewWithAPI(mock, nil, nil, nil, Options{})

	id, err := client.Send(
		origin(),
		"alice@example.org",
		[]string{"bob@example.org", "carol@example.org"},
		[]byte("raw message"),
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if id != "msg-123" {
		t.Errorf("expected MessageId to be returned, got %q", id)
	}
	if mock.callCount != 1 {
		t.Fatalf("expected 1 SendEmail call, got %d", mock.callCount)
	}
	got := mock.lastInput.Destination.ToAddresses
	if len(got) != 2 || got[0] != "bob@example.org" {
		t.Errorf("unexpected recipients: %v", got)
	}
	if string(mock.lastInput.Content.Raw.Data) != "raw message" {
		t.Errorf("raw data not forwarded intact")
	}
}

func TestSendDeniedSenderDoesNotCallSES(t *testing.T) {
	mock := &mockSES{}
	allowRe := regexp.MustCompile(`@example\.org$`)
	client := NewWithAPI(mock, nil, allowRe, nil, Options{})

	_, err := client.Send(
		origin(),
		"mallory@evil.com",
		[]string{"bob@example.org"},
		[]byte("x"),
	)
	if err == nil {
		t.Fatalf("expected denied-sender error")
	}
	// Fully denied sends are a permanent 5xx failure.
	if !strings.HasPrefix(err.Error(), "550") {
		t.Errorf("expected 550 reply, got %q", err.Error())
	}
	if mock.callCount != 0 {
		t.Errorf("expected no SES call for denied sender, got %d", mock.callCount)
	}
}

func TestSendMapsSESError(t *testing.T) {
	mock := &mockSES{err: errors.New("boom")}
	client := NewWithAPI(mock, nil, nil, nil, Options{})

	_, err := client.Send(
		origin(),
		"alice@example.org",
		[]string{"bob@example.org"},
		[]byte("x"),
	)
	if err == nil {
		t.Fatalf("expected an error")
	}
	// A generic (non-API) error maps to a transient 4xx reply, and the raw
	// upstream message must not leak onto the wire.
	if !strings.HasPrefix(err.Error(), "451") {
		t.Errorf("expected 451 reply, got %q", err.Error())
	}
	if strings.Contains(err.Error(), "boom") {
		t.Errorf("raw upstream error leaked to SMTP reply: %q", err.Error())
	}
}

func TestSendPartialRecipientsDeliversAllowedAndSucceeds(t *testing.T) {
	mock := &mockSES{msgID: "msg-9"}
	denyRe := regexp.MustCompile(`^admin@`)
	client := NewWithAPI(mock, nil, nil, denyRe, Options{})

	// The allowed recipient is delivered. Since delivery succeeded, the call
	// returns success (no error) to avoid a client retry re-delivering to the
	// allowed recipient.
	id, err := client.Send(
		origin(),
		"alice@example.org",
		[]string{"bob@example.org", "admin@example.org"},
		[]byte("x"),
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if id != "msg-9" {
		t.Errorf("expected MessageId, got %q", id)
	}
	if mock.callCount != 1 {
		t.Fatalf("expected 1 SES call, got %d", mock.callCount)
	}
	got := mock.lastInput.Destination.ToAddresses
	if len(got) != 1 || got[0] != "bob@example.org" {
		t.Errorf("expected only bob delivered, got %v", got)
	}
}

func TestNewWithAPIEmptyConfigSetBecomesNil(t *testing.T) {
	empty := ""
	client := NewWithAPI(&mockSES{}, &empty, nil, nil, Options{})
	if client.setName != nil {
		t.Errorf("expected empty configuration set to become nil")
	}
}
