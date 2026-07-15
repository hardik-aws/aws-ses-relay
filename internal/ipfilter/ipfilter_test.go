package ipfilter

import (
	"net"
	"testing"
	"time"
)

// mustParse parses allow-list entries or fails the test.
func mustParse(t *testing.T, entries ...string) []*net.IPNet {
	t.Helper()
	nets, err := ParseAllowed(entries)
	if err != nil {
		t.Fatalf("ParseAllowed(%v) error: %v", entries, err)
	}
	return nets
}

func TestWrapEmptyAllowlistIsPassthrough(t *testing.T) {
	inner := &fakeListener{}
	got := Wrap(inner, nil)
	if got != inner {
		t.Errorf("expected passthrough listener with empty allowlist")
	}
	got = Wrap(inner, []*net.IPNet{})
	if got != inner {
		t.Errorf("expected passthrough listener with empty slice")
	}
}

func TestParseAllowedRejectsInvalid(t *testing.T) {
	if _, err := ParseAllowed([]string{"not-an-ip"}); err == nil {
		t.Errorf("expected error for invalid IP")
	}
	if _, err := ParseAllowed([]string{"10.0.0.0/99"}); err == nil {
		t.Errorf("expected error for invalid CIDR")
	}
}

func TestParseAllowedSkipsBlankEntries(t *testing.T) {
	nets, err := ParseAllowed([]string{"", "  ", "10.0.0.1"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(nets) != 1 {
		t.Errorf("expected 1 network, got %d", len(nets))
	}
}

func TestAcceptAllowsAndDeniesByIP(t *testing.T) {
	allowedConn := &fakeConn{remote: "10.0.0.5:5000"}
	deniedConn := &fakeConn{remote: "192.168.1.9:6000"}
	inner := &fakeListener{conns: []net.Conn{deniedConn, allowedConn}}

	ln := Wrap(inner, mustParse(t, "10.0.0.5"))

	conn, err := ln.Accept()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if conn != allowedConn {
		t.Errorf("expected allowed connection to be returned")
	}
	if !deniedConn.closed {
		t.Errorf("expected denied connection to be closed")
	}
}

func TestAcceptMatchesCIDRRange(t *testing.T) {
	inRange := &fakeConn{remote: "10.0.7.42:5000"}
	outOfRange := &fakeConn{remote: "10.1.0.1:6000"}
	inner := &fakeListener{conns: []net.Conn{outOfRange, inRange}}

	ln := Wrap(inner, mustParse(t, "10.0.0.0/16"))

	conn, err := ln.Accept()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if conn != inRange {
		t.Errorf("expected in-range connection to be returned")
	}
	if !outOfRange.closed {
		t.Errorf("expected out-of-range connection to be closed")
	}
}

func TestAcceptClosesConnWithUnparseableAddr(t *testing.T) {
	badConn := &fakeConn{remote: "garbage"}
	goodConn := &fakeConn{remote: "10.0.0.5:5000"}
	inner := &fakeListener{conns: []net.Conn{badConn, goodConn}}

	ln := Wrap(inner, mustParse(t, "10.0.0.5"))

	conn, err := ln.Accept()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if conn != goodConn {
		t.Errorf("expected good connection to be returned")
	}
	if !badConn.closed {
		t.Errorf("expected connection with bad address to be closed")
	}
}

// --- test doubles ---

type fakeListener struct {
	conns []net.Conn
	i     int
}

func (l *fakeListener) Accept() (net.Conn, error) {
	if l.i >= len(l.conns) {
		return nil, net.ErrClosed
	}
	c := l.conns[l.i]
	l.i++
	return c, nil
}

func (l *fakeListener) Close() error   { return nil }
func (l *fakeListener) Addr() net.Addr { return &net.TCPAddr{} }

type fakeConn struct {
	remote string
	closed bool
}

func (c *fakeConn) Read([]byte) (int, error)         { return 0, nil }
func (c *fakeConn) Write([]byte) (int, error)        { return 0, nil }
func (c *fakeConn) Close() error                     { c.closed = true; return nil }
func (c *fakeConn) LocalAddr() net.Addr              { return fakeAddr("local") }
func (c *fakeConn) RemoteAddr() net.Addr             { return fakeAddr(c.remote) }
func (c *fakeConn) SetDeadline(time.Time) error      { return nil }
func (c *fakeConn) SetReadDeadline(time.Time) error  { return nil }
func (c *fakeConn) SetWriteDeadline(time.Time) error { return nil }

type fakeAddr string

func (a fakeAddr) Network() string { return "tcp" }
func (a fakeAddr) String() string  { return string(a) }
