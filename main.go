// Command aws-ses-relay is an SMTP server that relays received messages to the
// Amazon SES v2 API using credentials from an IAM role. It lets applications
// that only speak SMTP send mail through SES without long-lived SMTP secrets.
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/mhale/smtpd"

	"github.com/hardik-aws/aws-ses-relay/internal/admin"
	"github.com/hardik-aws/aws-ses-relay/internal/ipfilter"
	"github.com/hardik-aws/aws-ses-relay/internal/ratelimit"
	"github.com/hardik-aws/aws-ses-relay/internal/relay"
	sesrelay "github.com/hardik-aws/aws-ses-relay/internal/relay/ses"
)

// Flags default from SES_RELAY_* environment variables when set, so the relay
// can be configured entirely via the environment (e.g. in a container) while
// still allowing command-line overrides.
var (
	addr      = flag.String("a", envStr("SES_RELAY_ADDR", ":1025"), "TCP listen address")
	name      = flag.String("n", envStr("SES_RELAY_NAME", "AWS SES Relay"), "SMTP service name")
	host      = flag.String("h", envStr("SES_RELAY_HOSTNAME", ""), "Server hostname advertised in EHLO")
	certFile  = flag.String("c", envStr("SES_RELAY_TLS_CERT", ""), "TLS cert file")
	keyFile   = flag.String("k", envStr("SES_RELAY_TLS_KEY", ""), "TLS key file")
	startTLS  = flag.Bool("s", envBool("SES_RELAY_STARTTLS", false), "Require TLS via the STARTTLS extension")
	onlyTLS   = flag.Bool("t", envBool("SES_RELAY_TLS_ONLY", false), "Listen for implicit TLS connections only")
	setName   = flag.String("e", envStr("SES_RELAY_CONFIG_SET", ""), "Amazon SES configuration set name")
	ips       = flag.String("i", envStr("SES_RELAY_ALLOWED_IPS", ""), "Allowed client IPs/CIDRs (comma-separated); empty allows all")
	allowFrom = flag.String("l", envStr("SES_RELAY_ALLOW_FROM", ""), "Allowed sender emails regular expression")
	denyTo    = flag.String("d", envStr("SES_RELAY_DENY_TO", ""), "Denied recipient emails regular expression")
	maxSize   = flag.Int("size", envInt("SES_RELAY_MAX_SIZE", 10*1024*1024), "Maximum message size in bytes")
	timeout   = flag.Duration("timeout", envDur("SES_RELAY_TIMEOUT", 30*time.Second), "Per-connection idle timeout")

	adminAddr    = flag.String("admin", envStr("SES_RELAY_ADMIN_ADDR", ":9090"), "Admin HTTP address for health/metrics; empty disables")
	rateLimit    = flag.Float64("rate", envFloat("SES_RELAY_RATE", 0), "Per-IP messages/sec rate limit; 0 disables")
	rateBurst    = flag.Int("burst", envInt("SES_RELAY_BURST", 10), "Per-IP rate-limit burst")
	quotaGuard   = flag.Bool("quota-guard", envBool("SES_RELAY_QUOTA_GUARD", false), "Block sends when nearing the SES 24h quota")
	quotaThresh  = flag.Float64("quota-threshold", envFloat("SES_RELAY_QUOTA_THRESHOLD", 0.95), "Fraction of the 24h quota at which to block (0-1]")
	shutdownWait = flag.Duration("shutdown-timeout", envDur("SES_RELAY_SHUTDOWN_TIMEOUT", 20*time.Second), "Grace period for in-flight messages on shutdown")

	showVersion = flag.Bool("version", false, "Print version and exit")
)

// config holds validated configuration derived from the command-line flags.
type config struct {
	allowedNets []*net.IPNet
	relayClient relay.Client
	tlsConfig   *tls.Config
	quota       *sesrelay.QuotaGuard
}

// configure parses and validates the flags into a config, building the SES
// relay client. It returns an error on any invalid input so main can fail fast.
func configure() (*config, error) {
	var allowFromRegExp, denyToRegExp *regexp.Regexp
	var err error

	if *allowFrom != "" {
		allowFromRegExp, err = regexp.Compile(*allowFrom)
		if err != nil {
			return nil, errors.New("allowed sender emails: " + err.Error())
		}
	}
	if *denyTo != "" {
		denyToRegExp, err = regexp.Compile(*denyTo)
		if err != nil {
			return nil, errors.New("denied recipient emails: " + err.Error())
		}
	}

	limiter := ratelimit.New(*rateLimit, *rateBurst)
	quotaSettings := sesrelay.QuotaSettings{
		Enabled:   *quotaGuard,
		Threshold: *quotaThresh,
		Interval:  time.Minute,
	}

	client, guard, err := sesrelay.New(
		setName,
		allowFromRegExp,
		denyToRegExp,
		limiter,
		quotaSettings,
	)
	if err != nil {
		return nil, errors.New("aws config: " + err.Error())
	}

	cfg := &config{relayClient: client, quota: guard}

	if *ips != "" {
		nets, err := ipfilter.ParseAllowed(strings.Split(*ips, ","))
		if err != nil {
			return nil, err
		}
		cfg.allowedNets = nets
	}

	if *certFile != "" && *keyFile != "" {
		cfg.tlsConfig, err = loadTLSConfig(*certFile, *keyFile)
		if err != nil {
			return nil, err
		}
	}

	return cfg, nil
}

// loadTLSConfig builds a TLS configuration from the cert and key files,
// honoring an optional TLS_KEY_PASS passphrase for an encrypted key.
func loadTLSConfig(certFile, keyFile string) (*tls.Config, error) {
	// Delegate to smtpd's helpers via a throwaway server so encrypted keys are
	// supported identically to the SMTP server's own TLS handling.
	srv := &smtpd.Server{}
	keyPass := os.Getenv("TLS_KEY_PASS")
	var err error
	if keyPass != "" {
		err = srv.ConfigureTLSWithPassphrase(certFile, keyFile, keyPass)
	} else {
		err = srv.ConfigureTLS(certFile, keyFile)
	}
	if err != nil {
		return nil, errors.New("tls: " + err.Error())
	}
	srv.TLSConfig.MinVersion = tls.VersionTLS12
	return srv.TLSConfig, nil
}

// newServer constructs the smtpd server from validated config. The relay's
// Send is wired as a MsgIDHandler so the SES MessageId is echoed back to the
// client in the "250 Ok: queued as <id>" reply.
func newServer(cfg *config) *smtpd.Server {
	return &smtpd.Server{
		Addr:         *addr,
		MsgIDHandler: cfg.relayClient.Send,
		Appname:      *name,
		Hostname:     *host,
		TLSConfig:    cfg.tlsConfig,
		TLSRequired:  *startTLS,
		TLSListener:  *onlyTLS,
		MaxSize:      *maxSize,
		Timeout:      *timeout,
	}
}

// listen creates the network listener, applying implicit TLS if requested and
// wrapping it with the IP allow-list filter.
func listen(cfg *config, srv *smtpd.Server) (net.Listener, error) {
	var ln net.Listener
	var err error
	if srv.TLSConfig != nil && srv.TLSListener {
		ln, err = tls.Listen("tcp", srv.Addr, srv.TLSConfig)
	} else {
		ln, err = net.Listen("tcp", srv.Addr)
	}
	if err != nil {
		return nil, err
	}
	return ipfilter.Wrap(ln, cfg.allowedNets), nil
}

func run() error {
	cfg, err := configure()
	if err != nil {
		return err
	}
	srv := newServer(cfg)
	ln, err := listen(cfg, srv)
	if err != nil {
		return err
	}

	// Root context cancelled on the first termination signal, used to stop the
	// background quota refresh and trigger graceful shutdown.
	ctx, stop := signal.NotifyContext(
		context.Background(),
		syscall.SIGINT, syscall.SIGTERM,
	)
	defer stop()

	if cfg.quota != nil {
		go cfg.quota.Start(ctx)
	}

	var adminSrv *admin.Server
	if *adminAddr != "" {
		adminSrv = admin.New(*adminAddr)
		go func() {
			if err := adminSrv.Start(); err != nil &&
				!errors.Is(err, http.ErrServerClosed) {
				fmt.Fprintln(os.Stderr, "admin server:", err)
			}
		}()
	}

	serveErr := make(chan error, 1)
	go func() {
		serveErr <- srv.Serve(ln)
	}()

	if adminSrv != nil {
		adminSrv.SetReady(true)
	}

	select {
	case err := <-serveErr:
		// Serve returned on its own (listener error).
		return err
	case <-ctx.Done():
		// Signal received: drain in-flight messages within the grace period.
		if adminSrv != nil {
			adminSrv.SetReady(false)
		}
		shutdownCtx, cancel := context.WithTimeout(
			context.Background(), *shutdownWait,
		)
		defer cancel()
		if adminSrv != nil {
			_ = adminSrv.Shutdown(shutdownCtx)
		}
		return srv.Shutdown(shutdownCtx)
	}
}

func main() {
	flag.Parse()
	if *showVersion {
		fmt.Println(versionString(version, commit, date))
		return
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
