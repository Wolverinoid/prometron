package scraper

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

const testMetrics = `# HELP test_counter A test counter
# TYPE test_counter counter
test_counter 42
`

func TestScrape_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(testMetrics))
	}))
	defer srv.Close()

	sc := New(5 * time.Second)
	tgt := &Target{
		Address:   srv.Listener.Addr().String(),
		JobName:   "test",
		ScrapeURL: srv.URL + "/metrics",
	}

	result := sc.Scrape(context.Background(), tgt)
	if !result.Healthy {
		t.Errorf("expected healthy, got error: %s", result.Err)
	}
	if string(result.Body) != testMetrics {
		t.Errorf("unexpected body: %q", string(result.Body))
	}
}

func TestScrape_Failure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	sc := New(5 * time.Second)
	tgt := &Target{
		Address:   srv.Listener.Addr().String(),
		JobName:   "test",
		ScrapeURL: srv.URL + "/metrics",
	}

	result := sc.Scrape(context.Background(), tgt)
	if result.Healthy {
		t.Error("expected unhealthy result")
	}
	if result.Err == "" {
		t.Error("expected error message")
	}
}

func TestScrape_Timeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	sc := New(50 * time.Millisecond)
	tgt := &Target{
		Address:   srv.Listener.Addr().String(),
		JobName:   "test",
		ScrapeURL: srv.URL + "/metrics",
	}

	result := sc.Scrape(context.Background(), tgt)
	if result.Healthy {
		t.Error("expected timeout/unhealthy")
	}
}

func TestScrapeAll_Parallel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(testMetrics))
	}))
	defer srv.Close()

	sc := New(5 * time.Second)
	targets := []*Target{
		{Address: "t1", JobName: "test", ScrapeURL: srv.URL + "/metrics"},
		{Address: "t2", JobName: "test", ScrapeURL: srv.URL + "/metrics"},
		{Address: "t3", JobName: "test", ScrapeURL: srv.URL + "/metrics"},
	}

	results := sc.ScrapeAll(context.Background(), targets)
	if len(results) != 3 {
		t.Fatalf("expected 3 results, got %d", len(results))
	}
	for _, r := range results {
		if !r.Healthy {
			t.Errorf("expected healthy result for %s", r.Address)
		}
	}
}

func TestScrape_BasicAuth(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "admin" || pass != "secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(testMetrics))
	}))
	defer srv.Close()

	sc := New(5 * time.Second)

	// Without auth — should fail.
	tgt := &Target{
		Address:   srv.Listener.Addr().String(),
		JobName:   "test",
		ScrapeURL: srv.URL + "/metrics",
	}
	r := sc.Scrape(context.Background(), tgt)
	if r.Healthy {
		t.Error("expected failure without auth")
	}

	// With correct auth on the target — should succeed.
	tgt.Username = "admin"
	tgt.Password = "secret"
	r = sc.Scrape(context.Background(), tgt)
	if !r.Healthy {
		t.Errorf("expected success with auth, got: %s", r.Err)
	}
}
