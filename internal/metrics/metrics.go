// Package metrics defines the Prometheus collectors exposed by the relay.
package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// Result label values for the messages counter.
const (
	ResultSent     = "sent"
	ResultDenied   = "denied"
	ResultSESError = "ses_error"
	ResultRateLmt  = "rate_limited"
	ResultQuota    = "quota_blocked"
)

var (
	// Messages counts relay attempts by outcome.
	Messages = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "ses_relay_messages_total",
		Help: "Total relay attempts by result.",
	}, []string{"result"})

	// Recipients counts individual recipients accepted for delivery.
	Recipients = promauto.NewCounter(prometheus.CounterOpts{
		Name: "ses_relay_recipients_total",
		Help: "Total recipients submitted to SES.",
	})

	// SendDuration observes SES SendEmail latency in seconds.
	SendDuration = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "ses_relay_send_duration_seconds",
		Help:    "Latency of SES SendEmail calls.",
		Buckets: prometheus.DefBuckets,
	})

	// MessageBytes observes the size of relayed messages.
	MessageBytes = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "ses_relay_message_bytes",
		Help:    "Size of relayed messages in bytes.",
		Buckets: prometheus.ExponentialBuckets(1024, 2, 12),
	})
)

// IncMessage increments the messages counter for the given result.
func IncMessage(result string) {
	Messages.WithLabelValues(result).Inc()
}
