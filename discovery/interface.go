package discovery

import "context"

// Target represents a single scrape target.
type Target struct {
	Address     string // host:port
	Username    string // optional HTTP Basic Auth
	Password    string // optional HTTP Basic Auth
	TaskName    string // container name (swarm only)
	ServiceName string // swarm service name
	Environment string // environment label (swarm only, from config)
}

// Discoverer resolves a list of targets for a job.
type Discoverer interface {
	// Targets returns the current list of targets.
	// On error it should return the last known list (stale) and log the error.
	Targets(ctx context.Context) ([]Target, error)
}
