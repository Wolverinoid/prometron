package scraper

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"
)

// Result holds the raw metrics text and metadata from one scrape.
type Result struct {
	Address  string
	Instance string // container name (swarm) or address if not set
	JobName  string
	Body     []byte
	Healthy  bool
	ScrapedAt time.Time
	Duration  time.Duration
	Err      string
}

// Target is a scrape target with its state.
type Target struct {
	Address    string
	Instance   string // container name (swarm) or falls back to Address
	JobName    string
	ScrapeURL  string
	Username   string // optional HTTP Basic Auth
	Password   string // optional HTTP Basic Auth
	AuthSource string // "discovery", "job", or "" (none)

	mu             sync.Mutex
	healthy        bool
	lastScrape     time.Time
	lastError      string
	lastDurationMs int64
}

// instance returns the Instance label value: container name if set, otherwise Address.
func (t *Target) instance() string {
	if t.Instance != "" {
		return t.Instance
	}
	return t.Address
}

func (t *Target) SetResult(healthy bool, lastErr string, dur time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.healthy = healthy
	t.lastError = lastErr
	t.lastScrape = time.Now()
	t.lastDurationMs = dur.Milliseconds()
}

func (t *Target) Snapshot() TargetStatus {
	t.mu.Lock()
	defer t.mu.Unlock()
	var lastErr *string
	if t.lastError != "" {
		s := t.lastError
		lastErr = &s
	}
	return TargetStatus{
		Address:          t.Address,
		Healthy:          t.healthy,
		LastScrape:       t.lastScrape,
		LastError:        lastErr,
		ScrapeDurationMs: t.lastDurationMs,
	}
}

// TargetStatus is the JSON-serialisable status of a target.
type TargetStatus struct {
	Address          string     `json:"address"`
	Healthy          bool       `json:"healthy"`
	LastScrape       time.Time  `json:"last_scrape"`
	LastError        *string    `json:"last_error"`
	ScrapeDurationMs int64      `json:"scrape_duration_ms"`
}

// Scraper performs HTTP scrapes for a single job.
type Scraper struct {
	client  *http.Client
	timeout time.Duration
}

// New creates a Scraper.
func New(timeout time.Duration) *Scraper {
	return &Scraper{
		timeout: timeout,
		client: &http.Client{
			Timeout: timeout,
		},
	}
}

// Scrape fetches metrics from a single target URL with 1 retry on network error.
func (s *Scraper) Scrape(ctx context.Context, target *Target) Result {
	authSource := target.AuthSource
	if authSource == "" {
		authSource = "none"
	}
	slog.Info("scraping target",
		"job", target.JobName,
		"url", target.ScrapeURL,
		"auth", authSource)

	start := time.Now()
	body, err := s.doWithRetry(ctx, target.ScrapeURL, target.Username, target.Password)
	dur := time.Since(start)

	if err != nil {
		slog.Warn("scrape failed",
			"job", target.JobName,
			"target", target.Address,
			"duration_ms", dur.Milliseconds(),
			"error", err)
		target.SetResult(false, err.Error(), dur)
		return Result{
			Address:   target.Address,
			Instance:  target.instance(),
			JobName:   target.JobName,
			Healthy:   false,
			ScrapedAt: time.Now(),
			Duration:  dur,
			Err:       err.Error(),
		}
	}

	slog.Debug("scrape ok",
		"job", target.JobName,
		"target", target.Address,
		"duration_ms", dur.Milliseconds(),
		"bytes", len(body))
	target.SetResult(true, "", dur)
	return Result{
		Address:   target.Address,
		Instance:  target.instance(),
		JobName:   target.JobName,
		Body:      body,
		Healthy:   true,
		ScrapedAt: time.Now(),
		Duration:  dur,
	}
}

// ScrapeAll scrapes all targets in parallel and returns results.
func (s *Scraper) ScrapeAll(ctx context.Context, targets []*Target) []Result {
	results := make([]Result, len(targets))
	var wg sync.WaitGroup
	for i, t := range targets {
		wg.Add(1)
		go func(idx int, tgt *Target) {
			defer wg.Done()
			results[idx] = s.Scrape(ctx, tgt)
		}(i, t)
	}
	wg.Wait()
	return results
}

func (s *Scraper) doWithRetry(ctx context.Context, url, user, pass string) ([]byte, error) {
	body, err := s.do(ctx, url, user, pass)
	if err != nil {
		// 1 retry on any error
		body, err = s.do(ctx, url, user, pass)
	}
	return body, err
}

func (s *Scraper) do(ctx context.Context, url, user, pass string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	if user != "" {
		req.SetBasicAuth(user, pass)
	}

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("http: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status %d", resp.StatusCode)
	}

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read body: %w", err)
	}
	return data, nil
}
