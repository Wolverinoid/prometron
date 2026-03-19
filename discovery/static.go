package discovery

import "context"

// Static returns a fixed list of targets with no refresh.
type Static struct {
	targets []Target
}

// NewStatic creates a Static discoverer from a list of "host:port" strings.
func NewStatic(addresses []string) *Static {
	targets := make([]Target, len(addresses))
	for i, a := range addresses {
		targets[i] = Target{Address: a}
	}
	return &Static{targets: targets}
}

func (s *Static) Targets(_ context.Context) ([]Target, error) {
	return s.targets, nil
}
