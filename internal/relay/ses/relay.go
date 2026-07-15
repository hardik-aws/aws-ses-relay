// Package ses relays emails via the Amazon SES v2 API using credentials
// resolved from the default AWS provider chain (IAM role, environment, etc.).
package ses

import (
	"context"
	"fmt"
	"net"
	"regexp"
	"time"

	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/aws/aws-sdk-go-v2/service/sesv2/types"

	"github.com/hardik-aws/aws-ses-relay/internal/metrics"
	"github.com/hardik-aws/aws-ses-relay/internal/ratelimit"
	"github.com/hardik-aws/aws-ses-relay/internal/relay"
)

// defaultSendTimeout bounds each SES API call so a slow or hung request cannot
// pin an SMTP handler goroutine indefinitely.
const defaultSendTimeout = 10 * time.Second

// SendEmailAPI is the subset of the SES v2 client used by this package. It is
// an interface so tests can substitute a mock.
type SendEmailAPI interface {
	SendEmail(
		ctx context.Context,
		params *sesv2.SendEmailInput,
		optFns ...func(*sesv2.Options),
	) (*sesv2.SendEmailOutput, error)
}

// Client relays emails via Amazon SES v2.
type Client struct {
	api             SendEmailAPI
	setName         *string
	allowFromRegExp *regexp.Regexp
	denyToRegExp    *regexp.Regexp
	timeout         time.Duration
	limiter         *ratelimit.Limiter
	quota           *QuotaGuard
}

// Send filters the addresses and, for any allowed recipients, submits the raw
// message to SES. It returns the SES MessageId on success (for the SMTP
// "queued as" reply) and an SMTP-formatted error otherwise. Denied and
// successful attempts are both logged.
func (c Client) Send(
	origin net.Addr,
	from string,
	to []string,
	data []byte,
) (string, error) {
	// Per-IP rate limiting is checked first so overload is shed cheaply.
	ip := originIP(origin)
	if !c.limiter.Allow(ip) {
		metrics.IncMessage(metrics.ResultRateLmt)
		err := &smtpError{msg: "451 4.7.0 rate limit exceeded, slow down"}
		relay.Log(origin, &from, nil, err)
		return "", err
	}

	allowedRecipients, deniedRecipients, filterErr := relay.FilterAddresses(
		from,
		to,
		c.allowFromRegExp,
		c.denyToRegExp,
	)
	if filterErr != nil {
		relay.Log(origin, &from, deniedRecipients, filterErr)
	}
	// Nothing left to deliver: the send is fully denied (permanent 550).
	if len(allowedRecipients) == 0 {
		metrics.IncMessage(metrics.ResultDenied)
		return "", &smtpError{
			msg: fmt.Sprintf("550 5.7.1 %s", sanitizeText(filterErr)),
		}
	}

	// Quota guard: block once the account nears its 24-hour send cap.
	if !c.quota.Allow() {
		metrics.IncMessage(metrics.ResultQuota)
		err := &smtpError{msg: "451 4.7.0 send quota nearly exhausted, retry later"}
		relay.Log(origin, &from, allowedRecipients, err)
		return "", err
	}

	ctx, cancel := context.WithTimeout(context.Background(), c.timeout)
	defer cancel()

	start := time.Now()
	out, sendErr := c.api.SendEmail(ctx, &sesv2.SendEmailInput{
		ConfigurationSetName: c.setName,
		FromEmailAddress:     &from,
		Destination: &types.Destination{
			ToAddresses: derefAll(allowedRecipients),
		},
		Content: &types.EmailContent{
			Raw: &types.RawMessage{Data: data},
		},
	})
	metrics.SendDuration.Observe(time.Since(start).Seconds())

	relay.Log(origin, &from, allowedRecipients, sendErr)
	if sendErr != nil {
		metrics.IncMessage(metrics.ResultSESError)
		return "", mapSESError(sendErr)
	}

	metrics.IncMessage(metrics.ResultSent)
	metrics.Recipients.Add(float64(len(allowedRecipients)))
	metrics.MessageBytes.Observe(float64(len(data)))

	var msgID string
	if out != nil && out.MessageId != nil {
		msgID = *out.MessageId
	}
	// Allowed recipients were delivered; report success even if some
	// recipients were filtered out, to avoid duplicate delivery on retry.
	return msgID, nil
}

// originIP extracts the source IP string from a connection's remote address,
// falling back to the full address string if it cannot be split.
func originIP(origin net.Addr) string {
	if origin == nil {
		return ""
	}
	host, _, err := net.SplitHostPort(origin.String())
	if err != nil {
		return origin.String()
	}
	return host
}

// sanitizeText renders an internal filtering error as a short, wire-safe
// reason. Only a fixed, known set of messages is produced by FilterAddresses,
// but this keeps the SMTP reply free of any unexpected control characters.
func sanitizeText(err error) string {
	if err == nil {
		return "message rejected"
	}
	s := err.Error()
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if c := s[i]; c >= 0x20 && c != 0x7f {
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		return "message rejected"
	}
	return string(out)
}

// derefAll converts a slice of string pointers into a slice of strings, which
// is what the SES v2 API expects.
func derefAll(in []*string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s != nil {
			out = append(out, *s)
		}
	}
	return out
}

// Options configures optional Client behavior.
type Options struct {
	// Limiter, if non-nil, enforces a per-IP submission rate limit.
	Limiter *ratelimit.Limiter
	// Quota, if non-nil, blocks sends when the account nears its 24h cap.
	Quota *QuotaGuard
}

// QuotaSettings configures the optional send-quota guard built by New.
type QuotaSettings struct {
	Enabled   bool
	Threshold float64
	Interval  time.Duration
}

// New builds a Client backed by a real SES v2 API client. The AWS
// configuration (region, credentials) is resolved from the default provider
// chain: EC2 instance role, ECS/EKS task role, environment, or shared config.
// When quota.Enabled is set, a QuotaGuard is created around the same API
// client and returned so the caller can Start its background refresh loop.
func New(
	configurationSetName *string,
	allowFromRegExp *regexp.Regexp,
	denyToRegExp *regexp.Regexp,
	limiter *ratelimit.Limiter,
	quota QuotaSettings,
) (Client, *QuotaGuard, error) {
	cfg, err := config.LoadDefaultConfig(context.Background())
	if err != nil {
		return Client{}, nil, err
	}
	api := sesv2.NewFromConfig(cfg)

	var guard *QuotaGuard
	if quota.Enabled {
		guard = NewQuotaGuard(api, quota.Threshold, quota.Interval)
	}
	client := NewWithAPI(
		api,
		configurationSetName,
		allowFromRegExp,
		denyToRegExp,
		Options{Limiter: limiter, Quota: guard},
	)
	return client, guard, nil
}

// NewWithAPI builds a Client around an explicit SES API implementation. It is
// used by New and by tests.
func NewWithAPI(
	api SendEmailAPI,
	configurationSetName *string,
	allowFromRegExp *regexp.Regexp,
	denyToRegExp *regexp.Regexp,
	opts Options,
) Client {
	// An empty configuration-set string must be sent as nil, not a pointer to
	// "", or SES rejects it.
	if configurationSetName != nil && *configurationSetName == "" {
		configurationSetName = nil
	}
	return Client{
		api:             api,
		setName:         configurationSetName,
		allowFromRegExp: allowFromRegExp,
		denyToRegExp:    denyToRegExp,
		timeout:         defaultSendTimeout,
		limiter:         opts.Limiter,
		quota:           opts.Quota,
	}
}

// Compile-time assertion that Client satisfies the relay interface.
var _ relay.Client = Client{}
