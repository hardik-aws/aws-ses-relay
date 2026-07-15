# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project adheres
to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [1.0.0] - 2026-07-15

### Added

- Release pipeline: `.goreleaser.yaml` (schema v2) + `.github/workflows/release.yml`
  publish multi-arch (`linux/amd64` + `linux/arm64`) images to Docker Hub as
  `hardikaws/aws-ses-relay` and attach cross-compiled binaries (linux/darwin/windows
  × amd64/arm64) to a GitHub Release on every `v*` tag. The workflow guards that the
  tagged commit is an ancestor of `origin/main` (releases are main-only) and runs
  `go test ./...` before releasing.
- `Dockerfile.goreleaser`: minimal distroless runtime image assembled by GoReleaser
  from the prebuilt binary.
- Build-metadata stamping: `-version` flag prints `version`/`commit`/`date`, injected at
  link time via `-ldflags -X main.*`. Defaults to `dev` for `go build`/`go run`.
- `DOCKERHUB.md`: Docker Hub repository description.
- README **Alertmanager** section: use the relay as an Alertmanager `smtp_smarthost`
  to deliver alerts through SES without SMTP credentials.

### Security

- Build with Go 1.26.5 to pick up the `crypto/tls` fix for
  [GO-2026-5856](https://pkg.go.dev/vuln/GO-2026-5856) (Encrypted Client Hello
  privacy leak). Pinned in `go.mod` and both CI/release workflows.
