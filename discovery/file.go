package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"sync"
)

// fileSdGroup matches Prometheus file_sd_configs JSON format.
type fileSdGroup struct {
	Targets []string          `json:"targets"`
	Labels  map[string]string `json:"labels"`
}

// File reads targets from a Prometheus file_sd_configs JSON file.
type File struct {
	path string

	mu   sync.Mutex
	last []Target
}

// NewFile creates a File discoverer.
func NewFile(path string) *File {
	return &File{path: path}
}

func (f *File) Targets(_ context.Context) ([]Target, error) {
	data, err := os.ReadFile(f.path)
	if err != nil {
		f.mu.Lock()
		stale := f.last
		f.mu.Unlock()
		slog.Warn("file discovery failed, using stale targets",
			"path", f.path, "error", err, "stale_count", len(stale))
		return stale, fmt.Errorf("read file %q: %w", f.path, err)
	}

	var groups []fileSdGroup
	if err := json.Unmarshal(data, &groups); err != nil {
		f.mu.Lock()
		stale := f.last
		f.mu.Unlock()
		slog.Warn("file discovery parse error, using stale targets",
			"path", f.path, "error", err)
		return stale, fmt.Errorf("parse file %q: %w", f.path, err)
	}

	var targets []Target
	for _, g := range groups {
		for _, addr := range g.Targets {
			targets = append(targets, Target{Address: addr})
		}
	}

	f.mu.Lock()
	f.last = targets
	f.mu.Unlock()

	return targets, nil
}
