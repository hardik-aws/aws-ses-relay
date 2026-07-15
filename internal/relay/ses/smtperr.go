package ses

import (
	"context"
	"errors"
	"fmt"

	"github.com/aws/smithy-go"
)

// throttleCodes are SES/AWS error codes that indicate a transient
// rate/quota condition. They map to a retryable 4xx SMTP reply so a
// well-behaved client will back off and retry rather than drop the message.
var throttleCodes = map[string]struct{}{
	"Throttling":                             {},
	"ThrottlingException":                    {},
	"TooManyRequestsException":               {},
	"LimitExceededException":                 {},
	"ServiceUnavailable":                     {},
	"RequestThrottled":                       {},
	"ProvisionedThroughputExceededException": {},
}

// smtpError is an error whose Error() string is already formatted as a valid
// SMTP reply line ("<code> <enhanced> <text>"). smtpd echoes such strings to
// the client verbatim, so the text portion must never contain attacker- or
// AWS-controlled free-form data — only a sanitized, alphanumeric error code.
type smtpError struct {
	msg string
}

func (e *smtpError) Error() string { return e.msg }

// mapSESError translates an error from the SES SendEmail call into an SMTP
// reply. Retryable failures (server faults, throttling, timeouts) become 4xx;
// permanent client failures (e.g. rejected/verification) become 5xx.
//
// SECURITY: only the AWS error *code* — restricted to an alphanumeric
// allow-list via sanitizeCode — is placed into the wire-visible reply text.
// The raw AWS message is never embedded, preventing SMTP response injection
// via CRLF or crafted content in upstream error strings. Full detail is still
// captured in the JSON log by the caller.
func mapSESError(err error) error {
	if err == nil {
		return nil
	}

	// Timeouts / cancellations are transient: ask the client to retry.
	if errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, context.Canceled) {
		return &smtpError{msg: "451 4.4.2 upstream timeout, retry later"}
	}

	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		code := sanitizeCode(apiErr.ErrorCode())
		if _, ok := throttleCodes[apiErr.ErrorCode()]; ok {
			return &smtpError{
				msg: fmt.Sprintf("451 4.7.0 SES throttled (code: %s), retry later", code),
			}
		}
		switch apiErr.ErrorFault() {
		case smithy.FaultServer:
			return &smtpError{
				msg: fmt.Sprintf("451 4.3.0 SES temporary failure (code: %s), retry later", code),
			}
		case smithy.FaultClient:
			return &smtpError{
				msg: fmt.Sprintf("550 5.3.0 SES rejected message (code: %s)", code),
			}
		default:
			return &smtpError{
				msg: fmt.Sprintf("451 4.3.5 SES error (code: %s)", code),
			}
		}
	}

	// Unknown/transport error: transient, generic.
	return &smtpError{msg: "451 4.3.5 unable to relay message"}
}

// sanitizeCode returns s reduced to ASCII letters and digits, truncated to a
// sane length. This guarantees the value is safe to place in an SMTP reply
// line (no CR, LF, or protocol-significant bytes). An empty result becomes
// "unknown".
func sanitizeCode(s string) string {
	const maxLen = 64
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s) && len(out) < maxLen; i++ {
		c := s[i]
		if (c >= 'A' && c <= 'Z') ||
			(c >= 'a' && c <= 'z') ||
			(c >= '0' && c <= '9') {
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		return "unknown"
	}
	return string(out)
}
