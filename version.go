package main

import "fmt"

// Build metadata, set at link time by GoReleaser via
// -ldflags "-X main.version=... -X main.commit=... -X main.date=...".
// Defaults apply to `go build`/`go run` and local development.
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

// versionString renders the build banner printed by the -version flag. It is a
// pure function of its arguments so it can be unit-tested without touching the
// package-level link-time vars.
func versionString(version, commit, date string) string {
	return fmt.Sprintf("aws-ses-relay %s (commit %s, built %s)", version, commit, date)
}
