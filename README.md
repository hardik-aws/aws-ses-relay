# aws-ses-relay

**An SMTP front-end for Amazon SES that authenticates with an IAM role, not stored credentials.**

Point any application that speaks SMTP at this relay and its mail goes out
through the **Amazon SES v2 API**. No SMTP username/password, no AWS secret in
the app — credentials come from the standard AWS provider chain (EC2 instance
role, ECS/EKS task role, or environment).

---

## Contents

- [Why this exists](#why-this-exists)
- [Features](#features)
- [Architecture](#architecture)
- [Quick start](#quick-start)
- [Configuration](#configuration)
- [Access control](#access-control)
- [TLS](#tls)
- [IAM policy](#iam-policy)
- [Deliverability: SPF, DKIM, DMARC](#deliverability-spf-dkim-dmarc)
- [Send-quota guard](#send-quota-guard)
- [Observability](#observability)
- [Alertmanager](#alertmanager)
- [Deployment](#deployment)
- [Releases](#releases)
- [Graceful shutdown](#graceful-shutdown)
- [Security model](#security-model)
- [Development](#development)
- [License](#license)

---

## Why this exists

SES exposes an SMTP endpoint, but it authenticates with a static
username/password pair derived from an IAM user — a long-lived secret you must
store, rotate, and protect. The SES **API** authenticates with an IAM **role**:
short-lived, auto-rotated credentials, nothing to store.

`aws-ses-relay` bridges the two worlds — **SMTP in, IAM-role-authenticated SES
API out** — so legacy or third-party apps that only know SMTP send through SES
without ever holding an AWS secret.

## Features

- **IAM role auth** — zero static credentials; uses the default AWS provider chain.
- **IP / CIDR allowlist** enforced at connection-accept time, before any SMTP byte is read.
- **Sender allow / recipient deny** regex filters (defense-in-depth against relay abuse).
- **DoS hardening** — max message size cap and per-connection idle timeout.
- **Optional per-IP rate limiting** (token bucket).
- **Optional send-quota guard** — backs off before hitting the SES 24h cap.
- **Injection-safe SMTP replies** — SES errors mapped to fixed reply lines carrying only a sanitized code.
- **Health, readiness, and Prometheus metrics** on a separate admin port.
- **Graceful shutdown** — drains in-flight sends on `SIGTERM`.
- **Fully static binary** on a distroless non-root image; multi-arch (amd64 + arm64).
- **Configurable entirely by flags or `SES_RELAY_*` env vars.**

## Architecture

![aws-ses-relay architecture](architecture.svg)

A message flows down the numbered pipeline; each check can reject it, and the
reply code tells a well-behaved client whether to retry (`4xx`) or give up
(`5xx`). Source: [architecture.drawio](architecture.drawio) — edit in
[diagrams.net](https://app.diagrams.net) / draw.io.

## Quick start

```sh
# Off AWS, set the region explicitly; on EC2/ECS/EKS/Lambda it's auto-detected.
export AWS_REGION=us-east-1
go build -o out/aws-ses-relay .   # or: make build

# Listen on :1025, accept only from two internal hosts.
./out/aws-ses-relay -a :1025 -i 10.0.1.5,10.0.1.6
```

Send a test message with [swaks](https://github.com/jetmore/swaks):

```sh
swaks --server 127.0.0.1:1025 \
  --from you@your-verified-domain.com \
  --to recipient@example.com
```

The `From` address must be a verified SES identity (or under a verified domain).
While the account is in the SES sandbox, the recipient must be verified too.

## Configuration

Every setting takes a command-line flag **or** an environment variable. The flag
wins when both are set, so you can bake defaults into the environment and
override per-invocation.

| Flag                | Env var                      | Default         | Description                                                  |
| ---------------------| ------------------------------| -----------------| --------------------------------------------------------------|
| `-a`                | `SES_RELAY_ADDR`             | `:1025`         | TCP listen address                                           |
| `-n`                | `SES_RELAY_NAME`             | `AWS SES Relay` | SMTP service name                                            |
| `-h`                | `SES_RELAY_HOSTNAME`         | *(empty)*       | Hostname advertised in EHLO                                  |
| `-i`                | `SES_RELAY_ALLOWED_IPS`      | *(empty)*       | Allowed client IPs/CIDRs, comma-separated; empty = allow all |
| `-l`                | `SES_RELAY_ALLOW_FROM`       | *(empty)*       | Allowed sender regex; empty = all senders                    |
| `-d`                | `SES_RELAY_DENY_TO`          | *(empty)*       | Denied recipient regex; empty = none denied                  |
| `-e`                | `SES_RELAY_CONFIG_SET`       | *(empty)*       | SES configuration set name                                   |
| `-size`             | `SES_RELAY_MAX_SIZE`         | `10485760`      | Max message size in bytes (10 MB)                            |
| `-timeout`          | `SES_RELAY_TIMEOUT`          | `30s`           | Per-connection idle timeout                                  |
| `-c`                | `SES_RELAY_TLS_CERT`         | *(empty)*       | TLS certificate file                                         |
| `-k`                | `SES_RELAY_TLS_KEY`          | *(empty)*       | TLS private key file                                         |
| `-s`                | `SES_RELAY_STARTTLS`         | `false`         | Require TLS via STARTTLS                                     |
| `-t`                | `SES_RELAY_TLS_ONLY`         | `false`         | Listen for implicit TLS connections only                     |
| `-rate`             | `SES_RELAY_RATE`             | `0`             | Per-IP messages/sec; `0` disables                            |
| `-burst`            | `SES_RELAY_BURST`            | `10`            | Per-IP rate-limit burst                                      |
| `-quota-guard`      | `SES_RELAY_QUOTA_GUARD`      | `false`         | Block sends when nearing the SES 24h quota                   |
| `-quota-threshold`  | `SES_RELAY_QUOTA_THRESHOLD`  | `0.95`          | Fraction of the 24h quota at which to block, `(0-1]`         |
| `-admin`            | `SES_RELAY_ADMIN_ADDR`       | `:9090`         | Admin HTTP address (health/metrics); empty disables          |
| `-shutdown-timeout` | `SES_RELAY_SHUTDOWN_TIMEOUT` | `20s`           | Grace period to drain in-flight sends on shutdown            |

Two more environment variables are read directly (they have no flag):

| Variable       | Purpose                                                    |
| -------------- | ---------------------------------------------------------- |
| `AWS_REGION`   | SES endpoint region (see note below)                       |
| `TLS_KEY_PASS` | Passphrase for an encrypted TLS key file                   |

**Region resolution.** The relay never hard-codes a region — it uses the AWS
SDK's default chain: `AWS_REGION` / `AWS_DEFAULT_REGION`, then the shared config
profile, then **EC2 instance metadata (IMDS)**. On AWS compute the region is
usually auto-detected — EC2 reads it from IMDS, and ECS/EKS/Lambda inject
`AWS_REGION` for you. Set it explicitly only when running off-AWS (local, other
clouds), or to send from a region different from where the relay runs.

AWS credentials themselves are never passed as flags — they resolve from the
same default provider chain (instance/task role, shared config, or environment).

## Access control

### IP / CIDR allowlist

`-i` takes a comma-separated list; each entry is a single IP or a **CIDR range**
(a bare IP is treated as `/32` or `/128`). The check runs at connection-accept
time — a non-allowlisted source is closed **before** any SMTP command is read,
and no auth handshake is ever involved.

```sh
# Two hosts, a whole subnet, and IPv6 loopback.
./aws-ses-relay -i 10.0.1.5,10.0.2.0/24,::1
```

An unparseable entry makes the relay **fail fast at startup** rather than
silently drop the rule.

Leaving `-i` empty accepts any source that can reach the port — only safe on a
network-isolated segment (private subnet, container network with no external
ingress).

### Sender / recipient filtering

```sh
# Only accept senders on your domain.
./aws-ses-relay -l '@your-domain\.com$'

# Refuse mail to role accounts.
./aws-ses-relay -d '^(abuse|postmaster)@'
```

By default all senders are allowed and no recipients are denied. If the sender
is denied, every recipient is rejected. A message with *some* allowed recipients
is delivered to those and reported successful, so a retrying client will not
double-send.

### Rate limiting

An optional per-source-IP token bucket bounds how fast one client can submit.
Disabled by default (`-rate 0`).

```sh
# 5 messages/sec per client IP, bursting to 20.
./aws-ses-relay -rate 5 -burst 20
```

Over-limit submissions get `451 4.7.0` so senders back off and retry. Idle
per-IP buckets are evicted automatically.

## TLS

Supply your own certificate and key. STARTTLS-required:

```sh
./aws-ses-relay -c server.crt -k server.key -s
```

Implicit-TLS-only listener:

```sh
./aws-ses-relay -c server.crt -k server.key -t
```

Encrypted keys: pass the passphrase in `TLS_KEY_PASS`. The relay negotiates
TLS 1.2 or higher. Use `-s` or `-t` whenever the network is not fully trusted.

## IAM policy

Attach to the instance/task role the relay runs under. Scope `ses:FromAddress`
to the identities you actually send from:

```json
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Sid": "SESSend",
      "Effect": "Allow",
      "Action": "ses:SendEmail",
      "Resource": "*",
      "Condition": {
        "StringLike": { "ses:FromAddress": "*@your-domain.com" }
      }
    }
  ]
}
```

`ses:SendEmail` (SES v2) covers raw-message sends; a configuration set needs no
extra permission. When the [send-quota guard](#send-quota-guard) is enabled,
also grant `ses:GetAccount`:

```json
{
  "Sid": "SESQuota",
  "Effect": "Allow",
  "Action": "ses:GetAccount",
  "Resource": "*"
}
```

## Deliverability: SPF, DKIM, DMARC

The relay only changes transport — it does not sign or rewrite messages.
Deliverability depends on your SES **identity** being authenticated:

| Mechanism | What to do                                                                                          |
| --------- | --------------------------------------------------------------------------------------------------- |
| **SPF**   | Publish a record authorizing SES, e.g. `v=spf1 include:amazonses.com -all`.                          |
| **DKIM**  | Enable **Easy DKIM** on the verified domain identity; add the three CNAMEs SES generates. SES signs. |
| **DMARC** | Once SPF+DKIM pass and align, publish `v=DMARC1; p=none; rua=mailto:dmarc@your-domain.com`, then tighten to `quarantine`/`reject`. |

DKIM signing happens inside SES, so keep the headers your app sets — especially
the `From` domain — consistent with the verified identity or alignment breaks.

## Send-quota guard

SES caps sends per rolling 24 hours. With `-quota-guard` the relay polls
`ses:GetAccount` and, once usage crosses `-quota-threshold` (default `0.95`) of
the cap, replies `451 4.7.0` so senders retry later instead of hitting a hard
SES rejection.

```sh
./aws-ses-relay -quota-guard -quota-threshold 0.9
```

Fails **open**: if the lookup errors or hasn't run yet, mail passes. Unlimited
accounts are never blocked. Off by default.

## Observability

Unless disabled with `-admin ""`, an auxiliary HTTP server (default `:9090`)
serves:

| Path       | Meaning                                                      |
| ------------| --------------------------------------------------------------|
| `/healthz` | Liveness — always `200` while the process runs               |
| `/readyz`  | Readiness — `200` when accepting mail, `503` during shutdown |
| `/metrics` | Prometheus exposition                                        |

Key metrics:

| Metric                                   | Type      | Notes                                                              |
| ---------------------------------------- | --------- | ------------------------------------------------------------------ |
| `ses_relay_messages_total{result}`       | counter   | `result` ∈ `sent`, `denied`, `ses_error`, `rate_limited`, `quota_blocked` |
| `ses_relay_recipients_total`             | counter   | Recipients successfully handed to SES                             |
| `ses_relay_send_duration_seconds`        | histogram | SES `SendEmail` latency                                            |
| `ses_relay_message_bytes`                | histogram | Accepted message sizes                                            |

Plus the standard Go/process collectors. **The admin port is unauthenticated —
bind it to a private interface or disable it.**

## Alertmanager

Prometheus [Alertmanager](https://prometheus.io/docs/alerting/alertmanager/)
sends notifications over SMTP, but its email receiver needs a smarthost and,
normally, SMTP credentials. Point Alertmanager at this relay as its
`smtp_smarthost` and it delivers alerts through **SES with no SMTP
username/password** — the relay authenticates to SES with its IAM role.

```
Alertmanager ──SMTP──▶ aws-ses-relay ──IAM-role──▶ Amazon SES ──▶ inbox
```

### 1. Run the relay reachable from Alertmanager

Same host, same pod (sidecar), or same private network. Restrict who can submit
with the IP allowlist and lock the sender to your verified domain:

```sh
docker run -d --name ses-relay -p 1025:1025 \
  -e AWS_REGION=us-east-1 \
  hardikaws/aws-ses-relay \
  -i 10.0.0.0/8 \
  -l '.*@alerts\.example\.com$'
```

The `From` you configure in Alertmanager **must** be a verified SES identity and
must match `-l` (`SES_RELAY_ALLOW_FROM`) if that filter is set.

### 2. Configure Alertmanager

In `alertmanager.yml`, set the smarthost to the relay's SMTP address. Leave the
auth fields empty — the relay has no SMTP auth:

```yaml
global:
  smtp_smarthost: "ses-relay:1025"       # host:port of the relay
  smtp_from: "alerts@alerts.example.com" # verified SES identity
  smtp_require_tls: false                 # relay has no TLS by default (see below)

route:
  receiver: email-team

receivers:
  - name: email-team
    email_configs:
      - to: "oncall@example.com"
        send_resolved: true
```

Notes:

- **`smtp_require_tls: false`** is required unless the relay is started with TLS
  (`-s`/`-c`/`-k` or `-t`). Alertmanager only does STARTTLS, so if you want
  encryption on this hop, run the relay with `-s` (require STARTTLS) plus a cert
  and set `smtp_require_tls: true`. Keeping the relay on a trusted private
  network and terminating TLS at SES (which the relay always does) is a common
  setup.
- **No `smtp_auth_*` fields.** If you set them, Alertmanager tries `AUTH` and
  the handshake fails — the relay advertises no auth mechanisms.
- Per-receiver overrides (`email_configs[].smarthost`, `.from`, `.require_tls`)
  work the same way if you don't want them global.

### 3. Verify

Fire a test alert (or `amtool alert add test`) and watch the relay logs — each
attempt emits a JSON line — and its metrics:

```sh
curl -s localhost:9090/metrics | grep ses_relay_messages_total
```

`ses_relay_messages_total{result="sent"}` increments on delivery;
`result="denied"` means the sender/recipient filters rejected it (check `-l` vs
`smtp_from`). Scrape `/metrics` from the same Prometheus that drives
Alertmanager to alert on the relay itself (e.g. `rate(ses_relay_messages_total{result="ses_error"}[5m]) > 0`).

## Deployment

### Docker

Pull the published multi-arch image from Docker Hub:

```sh
docker run --rm -p 1025:1025 -p 9090:9090 \
  -e AWS_REGION=us-east-1 \
  hardikaws/aws-ses-relay -i 10.0.1.5
```

Or build it from source:

```sh
docker build -t aws-ses-relay .

docker run --rm -p 1025:1025 -p 9090:9090 \
  -e AWS_REGION=us-east-1 \
  aws-ses-relay -i 10.0.1.5
```

The image is built `FROM gcr.io/distroless/static:nonroot` — a static binary on
a base with no shell or package manager, running as the non-root `nonroot` user
(uid 65532). On ECS/EKS/Fargate, attach a task role with the
[IAM policy](#iam-policy); credentials are picked up automatically.

Multi-arch build (amd64 + arm64) with Buildx:

```sh
docker buildx build --platform linux/amd64,linux/arm64 -t aws-ses-relay .
```

### systemd

For an EC2 instance with an attached instance profile:

```ini
# /etc/systemd/system/aws-ses-relay.service
[Unit]
Description=AWS SES SMTP Relay
After=network-online.target
Wants=network-online.target

[Service]
Environment=AWS_REGION=us-east-1
ExecStart=/usr/local/bin/aws-ses-relay -a :1025 -i 10.0.1.5,10.0.1.6
User=relay
Group=relay
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
Restart=on-failure

[Install]
WantedBy=multi-user.target
```

```sh
sudo systemctl enable --now aws-ses-relay
```

`systemd` sends `SIGTERM` on stop, triggering graceful shutdown.

## Graceful shutdown

On `SIGINT`/`SIGTERM` the relay stops accepting connections, flips `/readyz` to
`503`, and drains in-flight sends for up to `-shutdown-timeout` (default 20s)
before exiting. Set your orchestrator's termination grace period at least as
long so messages already in `DATA` are not cut off.

## Releases

Releases are cut with [GoReleaser](https://goreleaser.com) and published on
every `v*` tag by [`.github/workflows/release.yml`](.github/workflows/release.yml).
The workflow first guards that the tagged commit is an ancestor of `origin/main`
(releases are main-only — a tag on a feature branch is rejected), runs the test
suite, then GoReleaser:

- cross-compiles `linux`/`darwin`/`windows` × `amd64`/`arm64` (CGO off) into
  `.tar.gz` (`.zip` on Windows) archives + `checksums.txt`, attached to a GitHub
  Release;
- builds and pushes multi-arch (`amd64` + `arm64`) images to Docker Hub as
  `hardikaws/aws-ses-relay:<version>` and `:latest`.

The binary is stamped with `version`/`commit`/`date` via `-ldflags` from the git
tag; `aws-ses-relay -version` prints the banner. See [`CHANGELOG.md`](CHANGELOG.md).

Cutting a release:

```sh
git tag v1.0.0
git push origin v1.0.0     # tag must point at a commit on main
```

Two repository secrets are required: `DOCKERHUB_USERNAME` and `DOCKERHUB_TOKEN`
(a Docker Hub access token with write scope for the `hardikaws/aws-ses-relay`
repo).

## Security model

- **No static AWS credentials** — IAM role only, via the default provider chain.
- **Allowlist enforced pre-protocol** — non-allowlisted sources are dropped before any SMTP byte is read.
- **Bounded resources** — `-size` caps message bytes, `-timeout` caps idle connections; optional `-rate` and `-quota-guard` shed abusive load.
- **No SMTP response injection** — SES errors become fixed reply lines carrying only a sanitized, alphanumeric error *code*; the raw AWS message (potential CRLF/crafted content) goes only to the JSON log, never the wire.
- **Minimal runtime** — static `CGO_ENABLED=0` binary on distroless non-root; only CA certs in the image.
- **Supply-chain checks in CI** — `govulncheck`, `staticcheck`, `go vet`, and `go test -race` on every change.
- **TLS 1.2+** available via `-s` / `-t`.
- Built on `aws-sdk-go-v2` (the v1 SDK used by the original reached end of support in July 2025).

## Logging

One JSON line per message: successes to stdout (`Error: null`), failures to
stderr with the error string. On success the client also receives the SES
`MessageId` in the `250 ... queued as <id>` reply.

```json
{"Time":"2026-07-07T15:08:42.4388893Z","IP":"10.0.1.5","From":"you@your-domain.com","To":["recipient@example.com"],"Error":null}
```

## Development

```sh
make build   # static binary → out/aws-ses-relay
make test    # go test -race ./...
make vet     # go vet
make lint    # staticcheck (installed separately)
make vuln    # govulncheck
make cover   # coverage report
make docker  # container image
```

## License

Released under the [MIT license](LICENSE.txt).
