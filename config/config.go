package config

import (
	"fmt"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

// Config is the root configuration structure.
type Config struct {
	Server  ServerConfig  `yaml:"server"`
	Logging LoggingConfig `yaml:"logging"`
	Scrape  ScrapeConfig  `yaml:"scrape"`
	Jobs    []JobConfig   `yaml:"jobs"`
}

type ServerConfig struct {
	Port      int             `yaml:"port"`
	TLS       TLSConfig       `yaml:"tls"`
	BasicAuth ServerBasicAuth `yaml:"basic_auth"`
}

// ServerBasicAuth configures HTTP Basic Auth for the /metrics endpoint.
type ServerBasicAuth struct {
	Enabled  bool   `yaml:"enabled"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

type TLSConfig struct {
	Enabled bool   `yaml:"enabled"`
	Cert    string `yaml:"cert"`
	Key     string `yaml:"key"`
}

type LoggingConfig struct {
	Level  string `yaml:"level"`
	Format string `yaml:"format"`
}

type ScrapeConfig struct {
	Interval Duration `yaml:"interval"`
	Timeout  Duration `yaml:"timeout"`
}

type JobConfig struct {
	Name        string            `yaml:"name"`
	Discovery   DiscoveryConfig   `yaml:"discovery"`
	Scrape      JobScrapeConfig   `yaml:"scrape"`
	ExtraLabels map[string]string `yaml:"extra_labels"`
}

type DiscoveryConfig struct {
	Mode        string    `yaml:"mode"`
	Service     string    `yaml:"service"`     // swarm
	Port        int       `yaml:"port"`        // swarm, dns
	Targets     []string  `yaml:"targets"`     // static
	Name        string    `yaml:"name"`        // dns
	Path        string    `yaml:"path"`        // file
	Environment string    `yaml:"environment"` // swarm
	BasicAuth   BasicAuth `yaml:"basic_auth"`  // static, dns
}

type JobScrapeConfig struct {
	Path      string    `yaml:"path"`
	Interval  Duration  `yaml:"interval"`
	Timeout   Duration  `yaml:"timeout"`
	BasicAuth BasicAuth `yaml:"basic_auth"`
}

type BasicAuth struct {
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

// Duration wraps time.Duration for YAML unmarshalling (e.g. "15s").
type Duration struct {
	time.Duration
}

func (d *Duration) UnmarshalYAML(value *yaml.Node) error {
	var s string
	if err := value.Decode(&s); err != nil {
		return err
	}
	dur, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("invalid duration %q: %w", s, err)
	}
	d.Duration = dur
	return nil
}

// Load reads and validates config from a YAML file.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}

	if err := validate(&cfg); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}

	applyDefaults(&cfg)
	return &cfg, nil
}

func validate(cfg *Config) error {
	if cfg.Server.Port == 0 {
		cfg.Server.Port = 9090
	}
	for i, job := range cfg.Jobs {
		if job.Name == "" {
			return fmt.Errorf("job[%d]: name is required", i)
		}
		mode := job.Discovery.Mode
		if mode == "" {
			return fmt.Errorf("job %q: discovery.mode is required", job.Name)
		}
		switch mode {
		case "swarm", "static", "dns", "file":
		default:
			return fmt.Errorf("job %q: unknown discovery mode %q", job.Name, mode)
		}
	}
	return nil
}

func applyDefaults(cfg *Config) {
	if cfg.Logging.Level == "" {
		cfg.Logging.Level = "info"
	}
	if cfg.Logging.Format == "" {
		cfg.Logging.Format = "json"
	}
	if cfg.Scrape.Interval.Duration == 0 {
		cfg.Scrape.Interval.Duration = 15 * time.Second
	}
	if cfg.Scrape.Timeout.Duration == 0 {
		cfg.Scrape.Timeout.Duration = 5 * time.Second
	}
	for i := range cfg.Jobs {
		job := &cfg.Jobs[i]
		if job.Scrape.Path == "" {
			job.Scrape.Path = "/metrics"
		}
		if job.Scrape.Interval.Duration == 0 {
			job.Scrape.Interval.Duration = cfg.Scrape.Interval.Duration
		}
		if job.Scrape.Timeout.Duration == 0 {
			job.Scrape.Timeout.Duration = cfg.Scrape.Timeout.Duration
		}
	}
}
