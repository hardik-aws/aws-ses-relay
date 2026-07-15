// Package relay provides the interface and shared helpers used to relay
// emails received over SMTP to an AWS email-sending API.
package relay

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"regexp"
	"time"
)

// Errors returned by FilterAddresses.
var (
	// ErrDeniedSender is returned when the sender address does not match the
	// configured allow-list regular expression.
	ErrDeniedSender = errors.New(
		"denied sender: sender does not match the allowed senders regexp",
	)

	// ErrDeniedRecipients is returned when one or more recipient addresses
	// match the configured deny-list regular expression.
	ErrDeniedRecipients = errors.New(
		"denied recipients: one or more recipients match the denied recipients regexp",
	)
)

// Client relays a single email message. It returns the upstream message ID on
// success, matching smtpd's MsgIDHandler signature so the ID can be surfaced in
// the SMTP "250 Ok: queued as <id>" reply.
type Client interface {
	Send(origin net.Addr, from string, to []string, data []byte) (string, error)
}

// logEntry is the structured JSON log record emitted per message.
type logEntry struct {
	Time  time.Time `json:"Time"`
	IP    *string   `json:"IP"`
	From  *string   `json:"From"`
	To    []*string `json:"To"`
	Error *string   `json:"Error"`
}

// Log writes a structured JSON record for a relay attempt. Successful attempts
// (err == nil) go to stdout; failures go to stderr.
func Log(origin net.Addr, from *string, to []*string, err error) {
	entry := &logEntry{
		Time: time.Now().UTC(),
		From: from,
		To:   to,
	}
	if tcpAddr, ok := origin.(*net.TCPAddr); ok {
		ip := tcpAddr.IP.String()
		entry.IP = &ip
	}
	out := os.Stdout
	if err != nil {
		errString := err.Error()
		entry.Error = &errString
		out = os.Stderr
	}
	b, marshalErr := json.Marshal(entry)
	if marshalErr != nil {
		fmt.Fprintln(os.Stderr, "log marshal error:", marshalErr)
		return
	}
	fmt.Fprintln(out, string(b))
}

// FilterAddresses validates the sender and recipients against the optional
// allow/deny regular expressions.
//
//   - If allowFromRegExp is set and the sender does not match, the sender is
//     denied: every recipient is returned as denied and ErrDeniedSender is
//     returned.
//   - Otherwise, each recipient matching denyToRegExp is denied. If any
//     recipient is denied, ErrDeniedRecipients is returned alongside the
//     allowed recipients so permitted mail can still be delivered.
func FilterAddresses(
	from string,
	to []string,
	allowFromRegExp *regexp.Regexp,
	denyToRegExp *regexp.Regexp,
) (allowedRecipients []*string, deniedRecipients []*string, err error) {
	allowedRecipients = []*string{}
	deniedRecipients = []*string{}
	if allowFromRegExp != nil && !allowFromRegExp.MatchString(from) {
		err = ErrDeniedSender
	}
	for k := range to {
		recipient := &to[k]
		// Deny every recipient if the sender is not allowed.
		if err != nil ||
			(denyToRegExp != nil && denyToRegExp.MatchString(*recipient)) {
			deniedRecipients = append(deniedRecipients, recipient)
		} else {
			allowedRecipients = append(allowedRecipients, recipient)
		}
	}
	if err == nil && len(deniedRecipients) > 0 {
		err = ErrDeniedRecipients
	}
	return
}
