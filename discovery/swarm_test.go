package discovery

import (
	"context"
	"testing"
)

func TestSwarm_Stale(t *testing.T) {
	s := NewSwarm("nonexistent_service_xyz", 8000, "")
	s.last = []Target{{Address: "10.0.1.1:8000"}}

	targets, err := s.Targets(context.Background())
	if err == nil {
		t.Skip("unexpected successful resolution")
	}
	if len(targets) != 1 || targets[0].Address != "10.0.1.1:8000" {
		t.Errorf("expected stale target, got %v", targets)
	}
}

func TestSwarm_EmptyStale(t *testing.T) {
	s := NewSwarm("nonexistent_service_xyz", 8000, "")
	targets, err := s.Targets(context.Background())
	if err == nil {
		t.Skip("unexpected successful resolution")
	}
	if len(targets) != 0 {
		t.Errorf("expected empty stale list, got %v", targets)
	}
}
