package discovery

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"sync"
)

// Swarm resolves Docker Swarm task IPs via DNS (tasks.<service>).
type Swarm struct {
	service  string
	port     int
	resolver *net.Resolver

	mu   sync.Mutex
	last []Target
}

// NewSwarm creates a Swarm discoverer.
func NewSwarm(service string, port int) *Swarm {
	return &Swarm{
		service:  service,
		port:     port,
		resolver: net.DefaultResolver,
	}
}

// newSwarmWithResolver is used in tests.
func newSwarmWithResolver(service string, port int, r *net.Resolver) *Swarm {
	return &Swarm{service: service, port: port, resolver: r}
}

func (s *Swarm) Targets(ctx context.Context) ([]Target, error) {
	hostname := fmt.Sprintf("tasks.%s", s.service)
	addrs, err := s.resolver.LookupHost(ctx, hostname)
	if err != nil {
		s.mu.Lock()
		stale := s.last
		s.mu.Unlock()
		slog.Warn("swarm discovery failed, using stale targets",
			"service", s.service, "error", err, "stale_count", len(stale))
		return stale, err
	}

	targets := make([]Target, len(addrs))
	for i, ip := range addrs {
		targets[i] = Target{Address: fmt.Sprintf("%s:%d", ip, s.port)}
	}

	s.mu.Lock()
	s.last = targets
	s.mu.Unlock()

	return targets, nil
}
