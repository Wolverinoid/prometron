package discovery

import (
	"context"
	"os"
	"testing"
)

func TestFile_Valid(t *testing.T) {
	content := `[{"targets":["10.0.0.1:9100","10.0.0.2:9100"],"labels":{"env":"prod"}}]`
	f, err := os.CreateTemp("", "prometron-test-*.json")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(f.Name())
	f.WriteString(content)
	f.Close()

	d := NewFile(f.Name())
	targets, err := d.Targets(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(targets) != 2 {
		t.Fatalf("expected 2 targets, got %d", len(targets))
	}
	if targets[0].Address != "10.0.0.1:9100" {
		t.Errorf("unexpected address: %s", targets[0].Address)
	}
}

func TestFile_Missing(t *testing.T) {
	d := NewFile("/nonexistent/path/targets.json")
	d.last = []Target{{Address: "stale:9100"}}

	targets, err := d.Targets(context.Background())
	if err == nil {
		t.Fatal("expected error for missing file")
	}
	if len(targets) != 1 || targets[0].Address != "stale:9100" {
		t.Errorf("expected stale target, got %v", targets)
	}
}

func TestFile_InvalidJSON(t *testing.T) {
	f, err := os.CreateTemp("", "prometron-test-*.json")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(f.Name())
	f.WriteString("not json")
	f.Close()

	d := NewFile(f.Name())
	_, err = d.Targets(context.Background())
	if err == nil {
		t.Fatal("expected parse error")
	}
}
