package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/prometron/prometron/config"
	"github.com/prometron/prometron/discovery"
)

const testMetrics = `# HELP test_gauge A test gauge
# TYPE test_gauge gauge
test_gauge 99
`

// mockDiscoverer returns a fixed list of targets.
type mockDiscoverer struct {
	targets []discovery.Target
}

func (m *mockDiscoverer) Targets(_ context.Context) ([]discovery.Target, error) {
	return m.targets, nil
}

func newTestServer(t *testing.T) (*Server, *httptest.Server) {
	t.Helper()

	// Start a mock metrics backend.
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(testMetrics))
	}))
	t.Cleanup(backend.Close)

	addr := backend.Listener.Addr().String()

	cfg := &config.Config{
		Server: config.ServerConfig{Port: 0},
		Scrape: config.ScrapeConfig{
			Interval: config.Duration{Duration: 100 * time.Millisecond},
			Timeout:  config.Duration{Duration: 5 * time.Second},
		},
		Jobs: []config.JobConfig{
			{
				Name: "test_job",
				Scrape: config.JobScrapeConfig{
					Path:     "/metrics",
					Interval: config.Duration{Duration: 100 * time.Millisecond},
					Timeout:  config.Duration{Duration: 5 * time.Second},
				},
				ExtraLabels: map[string]string{"env": "test"},
			},
		},
	}

	disc := map[string]discovery.Discoverer{
		"test_job": &mockDiscoverer{
			targets: []discovery.Target{{Address: addr}},
		},
	}

	srv := New(cfg, disc)
	return srv, backend
}

func TestHandleHealth(t *testing.T) {
	srv, _ := newTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()
	srv.handleHealth(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "ok") {
		t.Errorf("unexpected body: %s", w.Body.String())
	}
}

func TestHandleTargets(t *testing.T) {
	srv, backend := newTestServer(t)

	// Trigger a scrape so targets are populated.
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	srv.scrapeJob(ctx, srv.jobs[0])

	req := httptest.NewRequest(http.MethodGet, "/targets", nil)
	w := httptest.NewRecorder()
	srv.handleTargets(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", w.Code)
	}

	var resp targetsResponse
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode error: %v", err)
	}
	if len(resp.Jobs) != 1 {
		t.Fatalf("expected 1 job, got %d", len(resp.Jobs))
	}
	if resp.Jobs[0].Name != "test_job" {
		t.Errorf("unexpected job name: %s", resp.Jobs[0].Name)
	}
	_ = backend
}

func TestHandleMetrics_Integration(t *testing.T) {
	srv, _ := newTestServer(t)

	// Trigger a scrape.
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	srv.scrapeJob(ctx, srv.jobs[0])

	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	w := httptest.NewRecorder()
	srv.handleMetrics(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", w.Code)
	}

	body := w.Body.String()
	t.Logf("metrics output:\n%s", body)

	if !strings.Contains(body, "test_gauge") {
		t.Error("expected test_gauge in output")
	}
	if !strings.Contains(body, `job="test_job"`) {
		t.Error("expected job label in output")
	}
}

func TestHandleReady_NoTargets(t *testing.T) {
	cfg := &config.Config{
		Server: config.ServerConfig{Port: 0},
		Jobs:   []config.JobConfig{},
	}
	srv := New(cfg, map[string]discovery.Discoverer{})

	req := httptest.NewRequest(http.MethodGet, "/ready", nil)
	w := httptest.NewRecorder()
	srv.handleReady(w, req)

	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("expected 503, got %d", w.Code)
	}
}

func TestHandleMetrics_JobFilter(t *testing.T) {
	srv, _ := newTestServer(t)

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	srv.scrapeJob(ctx, srv.jobs[0])

	req := httptest.NewRequest(http.MethodGet, "/metrics?job=test_job", nil)
	w := httptest.NewRecorder()
	srv.handleMetrics(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", w.Code)
	}

	body := w.Body.String()
	if !strings.Contains(body, "test_gauge") {
		t.Error("expected test_gauge in filtered output")
	}

	// Filter for non-existent job — should return empty.
	req2 := httptest.NewRequest(http.MethodGet, "/metrics?job=nonexistent", nil)
	w2 := httptest.NewRecorder()
	srv.handleMetrics(w2, req2)
	if strings.Contains(w2.Body.String(), "test_gauge") {
		t.Error("should not contain metrics for non-existent job")
	}
}

func newTestServerWithAuth(t *testing.T) *Server {
	t.Helper()
	cfg := &config.Config{
		Server: config.ServerConfig{
			Port: 0,
			BasicAuth: config.ServerBasicAuth{
				Enabled:  true,
				Username: "admin",
				Password: "secret",
			},
		},
		Scrape: config.ScrapeConfig{
			Interval: config.Duration{Duration: 100 * time.Millisecond},
			Timeout:  config.Duration{Duration: 5 * time.Second},
		},
		Jobs: []config.JobConfig{},
	}
	return New(cfg, map[string]discovery.Discoverer{})
}

func TestMetricsBasicAuth_NoCredentials(t *testing.T) {
	srv := newTestServerWithAuth(t)

	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	w := httptest.NewRecorder()
	srv.metricsHandler()(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", w.Code)
	}
	if w.Header().Get("WWW-Authenticate") == "" {
		t.Error("expected WWW-Authenticate header")
	}
}

func TestMetricsBasicAuth_WrongCredentials(t *testing.T) {
	srv := newTestServerWithAuth(t)

	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	req.SetBasicAuth("admin", "wrong")
	w := httptest.NewRecorder()
	srv.metricsHandler()(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", w.Code)
	}
}

func TestMetricsBasicAuth_CorrectCredentials(t *testing.T) {
	srv := newTestServerWithAuth(t)

	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	req.SetBasicAuth("admin", "secret")
	w := httptest.NewRecorder()
	srv.metricsHandler()(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", w.Code)
	}
}

func TestMetricsBasicAuth_Disabled(t *testing.T) {
	// Default test server has no auth — should pass without credentials.
	srv, _ := newTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	w := httptest.NewRecorder()
	srv.metricsHandler()(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected 200 without auth, got %d", w.Code)
	}
}

func TestScrapeJob_UnhealthyTarget(t *testing.T) {
	cfg := &config.Config{
		Server: config.ServerConfig{Port: 0},
		Jobs: []config.JobConfig{
			{
				Name: "bad_job",
				Scrape: config.JobScrapeConfig{
					Path:     "/metrics",
					Interval: config.Duration{Duration: time.Second},
					Timeout:  config.Duration{Duration: 100 * time.Millisecond},
				},
			},
		},
	}
	disc := map[string]discovery.Discoverer{
		"bad_job": &mockDiscoverer{
			targets: []discovery.Target{{Address: "127.0.0.1:1"}}, // nothing listening
		},
	}
	srv := New(cfg, disc)

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	srv.scrapeJob(ctx, srv.jobs[0])

	srv.jobs[0].mu.RLock()
	results := srv.jobs[0].results
	srv.jobs[0].mu.RUnlock()

	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(results))
	}
	if results[0].Healthy {
		t.Error("expected unhealthy result for unreachable target")
	}
}
