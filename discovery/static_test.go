package discovery

import (
	"context"
	"testing"
)

func TestStatic(t *testing.T) {
	addrs := []string{"10.0.0.1:8080", "10.0.0.2:8080"}
	d := NewStatic(addrs, "", "")

	targets, err := d.Targets(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(targets) != 2 {
		t.Fatalf("expected 2 targets, got %d", len(targets))
	}
	if targets[0].Address != "10.0.0.1:8080" {
		t.Errorf("unexpected address: %s", targets[0].Address)
	}
}

func TestStaticEmpty(t *testing.T) {
	d := NewStatic(nil, "", "")
	targets, err := d.Targets(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(targets) != 0 {
		t.Errorf("expected 0 targets, got %d", len(targets))
	}
}

func TestStatic_BasicAuth(t *testing.T) {
	addrs := []string{"10.0.0.1:8080"}
	d := NewStatic(addrs, "user", "pass")

	targets, err := d.Targets(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if targets[0].Username != "user" || targets[0].Password != "pass" {
		t.Errorf("expected credentials on target, got user=%q pass=%q", targets[0].Username, targets[0].Password)
	}
}
