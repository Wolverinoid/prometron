package discovery

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"sync"
)

// DNS resolves A-records for a hostname and appends a fixed port.
type DNS struct {
	hostname string
	port     int
	resolver *net.Resolver

	mu   sync.Mutex
	last []Target
}

// NewDNS creates a DNS discoverer.
func NewDNS(hostname string, port int) *DNS {
	return &DNS{
		hostname: hostname,
		port:     port,
		resolver: net.DefaultResolver,
	}
}

// newDNSWithResolver is used in tests to inject a custom resolver.
func newDNSWithResolver(hostname string, port int, r *net.Resolver) *DNS {
	return &DNS{hostname: hostname, port: port, resolver: r}
}

func (d *DNS) Targets(ctx context.Context) ([]Target, error) {
	addrs, err := d.resolver.LookupHost(ctx, d.hostname)
	if err != nil {
		d.mu.Lock()
		stale := d.last
		d.mu.Unlock()
		slog.Warn("dns discovery failed, using stale targets",
			"hostname", d.hostname, "error", err, "stale_count", len(stale))
		return stale, err
	}

	targets := make([]Target, len(addrs))
	for i, ip := range addrs {
		targets[i] = Target{Address: fmt.Sprintf("%s:%d", ip, d.port)}
	}

	d.mu.Lock()
	d.last = targets
	d.mu.Unlock()

	return targets, nil
}
