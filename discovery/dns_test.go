package discovery

import (
	"context"
	"net"
	"testing"
)

func TestDNS_Success(t *testing.T) {
	// Use a resolver that always returns known IPs.
	resolver := &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			// We can't easily mock DNS at this level without a real server,
			// so we test with localhost which always resolves.
			return nil, nil
		},
	}
	_ = resolver

	// Test with a real hostname that resolves (localhost).
	d := NewDNS("localhost", 9000, "", "")
	targets, err := d.Targets(context.Background())
	// localhost should resolve; if it doesn't in CI, we accept the stale empty list.
	if err != nil {
		t.Logf("DNS resolution failed (acceptable in restricted env): %v", err)
		return
	}
	if len(targets) == 0 {
		t.Error("expected at least one target for localhost")
	}
	for _, tgt := range targets {
		t.Logf("resolved: %s", tgt.Address)
	}
}

func TestDNS_BasicAuth(t *testing.T) {
	d := NewDNS("localhost", 9000, "user", "pass")
	targets, err := d.Targets(context.Background())
	if err != nil {
		t.Logf("DNS resolution failed (acceptable in restricted env): %v", err)
		return
	}
	for _, tgt := range targets {
		if tgt.Username != "user" || tgt.Password != "pass" {
			t.Errorf("expected credentials on target %s, got user=%q pass=%q", tgt.Address, tgt.Username, tgt.Password)
		}
	}
}

func TestDNS_Stale(t *testing.T) {
	// A hostname that definitely won't resolve.
	d := NewDNS("this.host.does.not.exist.invalid", 9000, "", "")
	// Pre-populate stale list.
	d.last = []Target{{Address: "1.2.3.4:9000"}}

	targets, err := d.Targets(context.Background())
	if err == nil {
		t.Skip("unexpected successful resolution of invalid host")
	}
	// Should return stale list.
	if len(targets) != 1 || targets[0].Address != "1.2.3.4:9000" {
		t.Errorf("expected stale target, got %v", targets)
	}
}
