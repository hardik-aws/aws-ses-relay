package main

import (
	"testing"
	"time"
)

// resetFlags restores flag values to their defaults between tests.
func resetFlags() {
	*addr = ":1025"
	*name = "AWS SES Relay"
	*host = ""
	*certFile = ""
	*keyFile = ""
	*startTLS = false
	*onlyTLS = false
	*setName = ""
	*ips = ""
	*allowFrom = ""
	*denyTo = ""
	*maxSize = 10 * 1024 * 1024
	*timeout = 30 * time.Second
	*adminAddr = ":9090"
	*rateLimit = 0
	*rateBurst = 10
	*quotaGuard = false
	*quotaThresh = 0.95
	*shutdownWait = 20 * time.Second
}

func TestConfigureInvalidAllowFrom(t *testing.T) {
	resetFlags()
	*allowFrom = "("
	if _, err := configure(); err == nil {
		t.Error("expected error for invalid allow-from regexp")
	}
}

func TestConfigureInvalidDenyTo(t *testing.T) {
	resetFlags()
	*denyTo = "("
	if _, err := configure(); err == nil {
		t.Error("expected error for invalid deny-to regexp")
	}
}

func TestConfigureInvalidIP(t *testing.T) {
	resetFlags()
	*ips = "10.0.0.1,not-an-ip"
	if _, err := configure(); err == nil {
		t.Error("expected error for invalid client IP")
	}
}

func TestConfigureValidIPs(t *testing.T) {
	resetFlags()
	*ips = "10.0.0.1, 2001:4860:0:2001::68"
	cfg, err := configure()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(cfg.allowedNets) != 2 {
		t.Errorf("expected 2 allowed networks, got %v", cfg.allowedNets)
	}
}

func TestNewServerAppliesLimits(t *testing.T) {
	resetFlags()
	*maxSize = 12345
	*timeout = 7 * time.Second
	cfg, err := configure()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	srv := newServer(cfg)
	if srv.MaxSize != 12345 {
		t.Errorf("MaxSize not applied: got %d", srv.MaxSize)
	}
	if srv.Timeout != 7*time.Second {
		t.Errorf("Timeout not applied: got %v", srv.Timeout)
	}
	if srv.Appname != "AWS SES Relay" {
		t.Errorf("unexpected appname: %s", srv.Appname)
	}
}
