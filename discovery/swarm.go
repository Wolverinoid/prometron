package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const dockerSock = "/var/run/docker.sock"

// dockerContainer is a minimal subset of the Docker API container object.
type dockerContainer struct {
	Names           []string          `json:"Names"`
	NetworkSettings dockerNetSettings `json:"NetworkSettings"`
}

type dockerNetSettings struct {
	Networks map[string]dockerNetwork `json:"Networks"`
}

type dockerNetwork struct {
	IPAddress string `json:"IPAddress"`
}

// Swarm resolves Docker Swarm task IPs via DNS (tasks.<service>) and enriches
// each target with the container name fetched from the Docker API.
type Swarm struct {
	service     string
	port        int
	environment string
	resolver    *net.Resolver
	httpClient  *http.Client

	mu   sync.Mutex
	last []Target
}

// NewSwarm creates a Swarm discoverer.
func NewSwarm(service string, port int, environment string) *Swarm {
	return &Swarm{
		service:     service,
		port:        port,
		environment: environment,
		resolver:    net.DefaultResolver,
		httpClient:  newUnixClient(dockerSock),
	}
}

// newSwarmWithResolver is used in tests.
func newSwarmWithResolver(service string, port int, r *net.Resolver) *Swarm {
	return &Swarm{
		service:    service,
		port:       port,
		resolver:   r,
		httpClient: newUnixClient(dockerSock),
	}
}

// newUnixClient returns an http.Client that dials the given unix socket.
func newUnixClient(sockPath string) *http.Client {
	return &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "unix", sockPath)
			},
		},
	}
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

	// Build IP → container name map from Docker API.
	nameByIP := s.containerNamesByIP(ctx)

	targets := make([]Target, len(addrs))
	for i, ip := range addrs {
		containerName := nameByIP[ip]
		if containerName == "" {
			containerName = ip // fallback to IP if Docker API unavailable
		}
		targets[i] = Target{
			Address:     fmt.Sprintf("%s:%d", ip, s.port),
			TaskName:    containerName,
			ServiceName: s.service,
			Environment: s.environment,
		}
	}

	s.mu.Lock()
	s.last = targets
	s.mu.Unlock()

	return targets, nil
}

// containerNamesByIP queries the Docker API for containers belonging to this
// service and returns a map of IP address → container name.
func (s *Swarm) containerNamesByIP(ctx context.Context) map[string]string {
	url := fmt.Sprintf(
		"http://localhost/containers/json?filters={\"label\":[\"com.docker.swarm.service.name=%s\"]}",
		s.service,
	)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		slog.Warn("swarm: failed to build docker API request", "error", err)
		return nil
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		slog.Warn("swarm: docker API unavailable, container names will fall back to IPs",
			"service", s.service, "error", err)
		return nil
	}
	defer resp.Body.Close()

	var containers []dockerContainer
	if err := json.NewDecoder(resp.Body).Decode(&containers); err != nil {
		slog.Warn("swarm: failed to decode docker API response", "error", err)
		return nil
	}

	result := make(map[string]string, len(containers))
	for _, c := range containers {
		name := containerName(c.Names)
		for _, net := range c.NetworkSettings.Networks {
			if net.IPAddress != "" {
				result[net.IPAddress] = name
			}
		}
	}
	return result
}

// containerName picks the first name from the Docker names list and strips the
// leading slash that Docker prepends (e.g. "/stack_rag.1.abc" → "stack_rag.1.abc").
func containerName(names []string) string {
	if len(names) == 0 {
		return ""
	}
	return strings.TrimPrefix(names[0], "/")
}
