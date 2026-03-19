package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/prometron/prometron/config"
	"github.com/prometron/prometron/discovery"
	"github.com/prometron/prometron/server"
)

func main() {
	cfgPath := flag.String("config", "./config.yaml", "path to config.yaml")
	port := flag.Int("port", 0, "override server port (0 = use config)")
	logLevel := flag.String("log-level", "", "override log level (debug|info|warn|error)")
	flag.Parse()

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		slog.Error("failed to load config", "error", err)
		os.Exit(1)
	}

	// CLI overrides.
	if *port != 0 {
		cfg.Server.Port = *port
	}
	if *logLevel != "" {
		cfg.Logging.Level = *logLevel
	}

	setupLogger(cfg.Logging.Level, cfg.Logging.Format)

	// Build discoverers.
	discoverers := make(map[string]discovery.Discoverer, len(cfg.Jobs))
	for _, job := range cfg.Jobs {
		d, err := buildDiscoverer(job.Discovery)
		if err != nil {
			slog.Error("failed to build discoverer", "job", job.Name, "error", err)
			os.Exit(1)
		}
		discoverers[job.Name] = d
	}

	srv := server.New(cfg, discoverers)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := srv.Run(ctx); err != nil {
		slog.Error("server error", "error", err)
		os.Exit(1)
	}
}

func buildDiscoverer(cfg config.DiscoveryConfig) (discovery.Discoverer, error) {
	switch cfg.Mode {
	case "static":
		return discovery.NewStatic(cfg.Targets, cfg.BasicAuth.Username, cfg.BasicAuth.Password), nil
	case "dns":
		return discovery.NewDNS(cfg.Name, cfg.Port, cfg.BasicAuth.Username, cfg.BasicAuth.Password), nil
	case "swarm":
		return discovery.NewSwarm(cfg.Service, cfg.Port, cfg.Environment), nil
	case "file":
		return discovery.NewFile(cfg.Path), nil
	default:
		return nil, nil // validated earlier
	}
}

func setupLogger(level, format string) {
	var lvl slog.Level
	switch level {
	case "debug":
		lvl = slog.LevelDebug
	case "warn":
		lvl = slog.LevelWarn
	case "error":
		lvl = slog.LevelError
	default:
		lvl = slog.LevelInfo
	}

	opts := &slog.HandlerOptions{Level: lvl}
	var handler slog.Handler
	if format == "text" {
		handler = slog.NewTextHandler(os.Stdout, opts)
	} else {
		handler = slog.NewJSONHandler(os.Stdout, opts)
	}
	slog.SetDefault(slog.New(handler))
}
