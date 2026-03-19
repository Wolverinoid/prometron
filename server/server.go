package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/prometron/prometron/config"
	"github.com/prometron/prometron/discovery"
	"github.com/prometron/prometron/merger"
	"github.com/prometron/prometron/scraper"
)

// JobState holds runtime state for one configured job.
type JobState struct {
	cfg        config.JobConfig
	discoverer discovery.Discoverer
	sc         *scraper.Scraper

	mu      sync.RWMutex
	targets []*scraper.Target
	results []scraper.Result
}

// Server is the main HTTP server.
type Server struct {
	cfg    *config.Config
	jobs   []*JobState
	httpSrv *http.Server
}

// New creates a Server from config and a map of discoverers (keyed by job name).
func New(cfg *config.Config, discoverers map[string]discovery.Discoverer) *Server {
	jobs := make([]*JobState, 0, len(cfg.Jobs))
	for _, jcfg := range cfg.Jobs {
		disc := discoverers[jcfg.Name]
		sc := scraper.New(jcfg.Scrape.Timeout.Duration)
		jobs = append(jobs, &JobState{
			cfg:        jcfg,
			discoverer: disc,
			sc:         sc,
		})
	}

	s := &Server{cfg: cfg, jobs: jobs}

	mux := http.NewServeMux()
	mux.HandleFunc("/metrics", s.metricsHandler())
	mux.HandleFunc("/targets", s.handleTargets)
	mux.HandleFunc("/health", s.handleHealth)
	mux.HandleFunc("/ready", s.handleReady)

	s.httpSrv = &http.Server{
		Addr:    fmt.Sprintf(":%d", cfg.Server.Port),
		Handler: mux,
	}
	return s
}

// Run starts the scrape loops and HTTP server. Blocks until ctx is cancelled.
func (s *Server) Run(ctx context.Context) error {
	slog.Info("starting prometron", "port", s.cfg.Server.Port)

	// Start per-job scrape loops.
	for _, job := range s.jobs {
		go s.scrapeLoop(ctx, job)
	}

	// Start HTTP server.
	errCh := make(chan error, 1)
	go func() {
		var err error
		if s.cfg.Server.TLS.Enabled {
			err = s.httpSrv.ListenAndServeTLS(
				s.cfg.Server.TLS.Cert,
				s.cfg.Server.TLS.Key,
			)
		} else {
			err = s.httpSrv.ListenAndServe()
		}
		if err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
	}()

	select {
	case <-ctx.Done():
		slog.Info("shutting down")
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return s.httpSrv.Shutdown(shutCtx)
	case err := <-errCh:
		return err
	}
}

func (s *Server) scrapeLoop(ctx context.Context, job *JobState) {
	ticker := time.NewTicker(job.cfg.Scrape.Interval.Duration)
	defer ticker.Stop()

	// Scrape immediately on start.
	s.scrapeJob(ctx, job)

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.scrapeJob(ctx, job)
		}
	}
}

func (s *Server) scrapeJob(ctx context.Context, job *JobState) {
	// Refresh targets from discovery.
	discovered, err := job.discoverer.Targets(ctx)
	if err != nil {
		slog.Warn("discovery error", "job", job.cfg.Name, "error", err)
		// Continue with stale targets (discoverer already returns stale list).
	}

	// Build scraper.Target list.
	targets := make([]*scraper.Target, len(discovered))
	for i, d := range discovered {
		// Per-target credentials (from discovery) take priority over job-level scrape.basic_auth.
		username := d.Username
		password := d.Password
		authSource := ""
		if username != "" {
			authSource = "discovery"
		} else if job.cfg.Scrape.BasicAuth.Username != "" {
			username = job.cfg.Scrape.BasicAuth.Username
			password = job.cfg.Scrape.BasicAuth.Password
			authSource = "job"
		}
		targets[i] = &scraper.Target{
			Address:    d.Address,
			Instance:   d.TaskName, // container name for swarm; empty for other modes (falls back to Address)
			JobName:    job.cfg.Name,
			ScrapeURL:  fmt.Sprintf("http://%s%s", d.Address, job.cfg.Scrape.Path),
			Username:   username,
			Password:   password,
			AuthSource: authSource,
		}
	}

	// Scrape all in parallel.
	results := job.sc.ScrapeAll(ctx, targets)

	job.mu.Lock()
	job.targets = targets
	job.results = results
	job.mu.Unlock()
}

// allResults returns a flat list of all current scrape results across all jobs.
func (s *Server) allResults(filterJob string) []scraper.Result {
	var out []scraper.Result
	for _, job := range s.jobs {
		if filterJob != "" && job.cfg.Name != filterJob {
			continue
		}
		job.mu.RLock()
		out = append(out, job.results...)
		job.mu.RUnlock()
	}
	return out
}

// metricsHandler returns the /metrics handler, wrapped with Basic Auth if enabled.
func (s *Server) metricsHandler() http.HandlerFunc {
	if !s.cfg.Server.BasicAuth.Enabled {
		return s.handleMetrics
	}
	return func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != s.cfg.Server.BasicAuth.Username || pass != s.cfg.Server.BasicAuth.Password {
			w.Header().Set("WWW-Authenticate", `Basic realm="prometron"`)
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		s.handleMetrics(w, r)
	}
}

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	jobFilter := r.URL.Query().Get("job")

	// Collect extra labels for the filtered job (or empty if all jobs).
	var extraLabels map[string]string
	if jobFilter != "" {
		for _, job := range s.jobs {
			if job.cfg.Name == jobFilter {
				extraLabels = job.cfg.ExtraLabels
				break
			}
		}
	}

	results := s.allResults(jobFilter)

	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")

	// When merging all jobs we pass nil extra labels — each result carries its own.
	// For simplicity we merge per-job extra labels inline in the merger.
	// Here we pass the per-job extra labels only when filtering by job.
	if err := merger.MergeWriter(w, results, extraLabels); err != nil {
		slog.Error("merge error", "error", err)
	}
}

type targetsResponse struct {
	Jobs []jobStatus `json:"jobs"`
}

type jobStatus struct {
	Name    string                `json:"name"`
	Targets []scraper.TargetStatus `json:"targets"`
}

func (s *Server) handleTargets(w http.ResponseWriter, r *http.Request) {
	resp := targetsResponse{Jobs: make([]jobStatus, 0, len(s.jobs))}
	for _, job := range s.jobs {
		job.mu.RLock()
		statuses := make([]scraper.TargetStatus, len(job.targets))
		for i, t := range job.targets {
			statuses[i] = t.Snapshot()
		}
		job.mu.RUnlock()
		resp.Jobs = append(resp.Jobs, jobStatus{Name: job.cfg.Name, Targets: statuses})
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"status":"ok"}`))
}

func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	for _, job := range s.jobs {
		job.mu.RLock()
		for _, t := range job.targets {
			snap := t.Snapshot()
			job.mu.RUnlock()
			if snap.Healthy {
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`{"status":"ready"}`))
				return
			}
			job.mu.RLock()
		}
		job.mu.RUnlock()
	}
	w.WriteHeader(http.StatusServiceUnavailable)
	w.Write([]byte(`{"status":"not ready"}`))
}
