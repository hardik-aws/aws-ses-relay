package ses

import (
	"context"
	"strings"
	"testing"

	"github.com/aws/smithy-go"
)

func TestMapSESErrorNil(t *testing.T) {
	if err := mapSESError(nil); err != nil {
		t.Errorf("expected nil, got %v", err)
	}
}

func TestMapSESErrorTimeout(t *testing.T) {
	err := mapSESError(context.DeadlineExceeded)
	if !strings.HasPrefix(err.Error(), "451") {
		t.Errorf("expected 451 for timeout, got %q", err.Error())
	}
}

func TestMapSESErrorClientFaultIsPermanent(t *testing.T) {
	apiErr := &smithy.GenericAPIError{
		Code:    "MessageRejected",
		Message: "Email address is not verified",
		Fault:   smithy.FaultClient,
	}
	err := mapSESError(apiErr)
	if !strings.HasPrefix(err.Error(), "550") {
		t.Errorf("expected 550 for client fault, got %q", err.Error())
	}
	if !strings.Contains(err.Error(), "MessageRejected") {
		t.Errorf("expected error code in reply, got %q", err.Error())
	}
}

func TestMapSESErrorServerFaultIsRetryable(t *testing.T) {
	apiErr := &smithy.GenericAPIError{
		Code:  "InternalFailure",
		Fault: smithy.FaultServer,
	}
	err := mapSESError(apiErr)
	if !strings.HasPrefix(err.Error(), "451") {
		t.Errorf("expected 451 for server fault, got %q", err.Error())
	}
}

func TestMapSESErrorThrottleIsRetryable(t *testing.T) {
	apiErr := &smithy.GenericAPIError{
		Code:  "Throttling",
		Fault: smithy.FaultClient, // throttling classified as retryable regardless
	}
	err := mapSESError(apiErr)
	if !strings.HasPrefix(err.Error(), "451") {
		t.Errorf("expected 451 for throttling, got %q", err.Error())
	}
}

// TestMapSESErrorNoInjection ensures a malicious upstream error code cannot
// smuggle CRLF or extra reply lines onto the SMTP wire.
func TestMapSESErrorNoInjection(t *testing.T) {
	apiErr := &smithy.GenericAPIError{
		Code:    "Bad\r\n250 Injected",
		Message: "attacker\r\ncontrolled",
		Fault:   smithy.FaultClient,
	}
	err := mapSESError(apiErr)
	if strings.ContainsAny(err.Error(), "\r\n") {
		t.Errorf("SMTP reply contains CR/LF: %q", err.Error())
	}
	if strings.Contains(err.Error(), "Injected") {
		// The space is stripped by sanitizeCode, so "250Injected" would remain;
		// assert the dangerous token with a space (a new reply line) is gone.
		if strings.Contains(err.Error(), "250 Injected") {
			t.Errorf("injected reply line survived: %q", err.Error())
		}
	}
}

func TestSanitizeCode(t *testing.T) {
	if got := sanitizeCode(""); got != "unknown" {
		t.Errorf("empty -> %q, want unknown", got)
	}
	if got := sanitizeCode("!!!"); got != "unknown" {
		t.Errorf("all-symbols -> %q, want unknown", got)
	}
	if got := sanitizeCode("Abc123"); got != "Abc123" {
		t.Errorf("alnum -> %q, want Abc123", got)
	}
	if got := sanitizeCode("A B\tC"); got != "ABC" {
		t.Errorf("whitespace stripped -> %q, want ABC", got)
	}
}
