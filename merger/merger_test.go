package merger

import (
	"strings"
	"testing"

	"github.com/prometron/prometron/scraper"
)

const sampleMetrics = `# HELP http_requests_total Total HTTP requests
# TYPE http_requests_total counter
http_requests_total{method="GET",code="200"} 1027
# HELP go_goroutines Number of goroutines
# TYPE go_goroutines gauge
go_goroutines 42
`

func TestMerge_Labels(t *testing.T) {
	results := []scraper.Result{
		{
			Address: "10.0.0.1:8080",
			JobName: "api",
			Body:    []byte(sampleMetrics),
			Healthy: true,
		},
	}

	out, err := Merge(results, map[string]string{"env": "prod"})
	if err != nil {
		t.Fatalf("merge error: %v", err)
	}

	s := string(out)
	t.Logf("merged output:\n%s", s)

	if !strings.Contains(s, `job="api"`) {
		t.Error("missing job label")
	}
	if !strings.Contains(s, `container="10.0.0.1:8080"`) {
		t.Error("missing container label")
	}
	if !strings.Contains(s, `env="prod"`) {
		t.Error("missing extra label env")
	}
}

func TestMerge_DeduplicatesHelpType(t *testing.T) {
	results := []scraper.Result{
		{Address: "10.0.0.1:8080", JobName: "api", Body: []byte(sampleMetrics), Healthy: true},
		{Address: "10.0.0.2:8080", JobName: "api", Body: []byte(sampleMetrics), Healthy: true},
	}

	out, err := Merge(results, nil)
	if err != nil {
		t.Fatalf("merge error: %v", err)
	}

	s := string(out)
	// HELP should appear only once per metric name.
	count := strings.Count(s, "# HELP http_requests_total")
	if count != 1 {
		t.Errorf("expected 1 HELP line for http_requests_total, got %d", count)
	}
	count = strings.Count(s, "# TYPE http_requests_total")
	if count != 1 {
		t.Errorf("expected 1 TYPE line for http_requests_total, got %d", count)
	}
}

func TestMerge_SkipsUnhealthy(t *testing.T) {
	results := []scraper.Result{
		{Address: "10.0.0.1:8080", JobName: "api", Body: []byte(sampleMetrics), Healthy: true},
		{Address: "10.0.0.2:8080", JobName: "api", Body: []byte(sampleMetrics), Healthy: false},
	}

	out, err := Merge(results, nil)
	if err != nil {
		t.Fatalf("merge error: %v", err)
	}

	s := string(out)
	if strings.Contains(s, `container="10.0.0.2:8080"`) {
		t.Error("unhealthy target should not appear in output")
	}
}

func TestMerge_Empty(t *testing.T) {
	out, err := Merge(nil, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(out) != 0 {
		t.Errorf("expected empty output, got %q", string(out))
	}
}
