# prometron

A Go service — universal aggregating proxy for Prometheus metrics.

Prometron scrapes multiple targets across different discovery backends, merges the results into a single Prometheus exposition endpoint, and injects `job` / `instance` / extra labels automatically.

---

## Table of Contents

- [Overview](#overview)
- [Build](#build)
- [Run](#run)
- [Configuration](#configuration)
  - [Top-level fields](#top-level-fields)
  - [Discovery modes](#discovery-modes)
  - [Full example](#full-example)
- [HTTP Endpoints](#http-endpoints)
- [Docker](#docker)
- [CI](#ci)
- [Tests](#tests)

---

## Overview

```
Prometheus ──scrape──▶ :9090/metrics
                              │
                         prometron
                              │
              ┌───────────────┼───────────────┐
           swarm            static          dns / file
        (tasks.svc)      (host:port)      (A-records / JSON)
```

- Scrapes all targets in parallel on a per-job ticker.
- Merges raw Prometheus text, deduplicating `# HELP` / `# TYPE` lines.
- Injects `job`, `instance`, and any `extra_labels` into every metric.
- Falls back to the last known target list when discovery fails (stale mode).
- Supports optional TLS and per-job Basic Auth.

---

## Build

**Requirements:** Go 1.22+

```bash
git clone https://github.com/Wolverinoid/prometron
cd prometron
go mod download
go build -o prometron .
```

---

## Run

```bash
# Default — reads ./config.yaml
./prometron

# Custom config path
./prometron --config /etc/prometron/config.yaml

# Override port and log level at runtime
./prometron --config config.yaml --port 9091 --log-level debug
```

| Flag | Default | Description |
|------|---------|-------------|
| `--config` | `./config.yaml` | Path to config file |
| `--port` | *(from config)* | Override server port |
| `--log-level` | *(from config)* | Override log level (`debug\|info\|warn\|error`) |

---

## Configuration

Config is a YAML file. Durations use Go notation: `15s`, `1m`, `500ms`.

### Top-level fields

```yaml
server:
  port: 9090          # listening port (default 9090)
  tls:
    enabled: false    # enable HTTPS
    cert: /certs/tls.crt
    key:  /certs/tls.key
  basic_auth:
    enabled: false    # protect /metrics with HTTP Basic Auth
    username: admin
    password: secret

logging:
  level: info         # debug | info | warn | error  (default: info)
  format: json        # json | text                  (default: json)

scrape:
  interval: 15s       # global default scrape interval (default: 15s)
  timeout: 5s         # global default scrape timeout  (default: 5s)

jobs:
  - ...               # list of job definitions (see below)
```

### Job fields

```yaml
jobs:
  - name: my_job                  # required, unique
    discovery:
      mode: static                # required: static | dns | swarm | file
      # mode-specific fields (see Discovery modes below)
      basic_auth:                 # credentials used by scraper when fetching /metrics (static & dns)
        username: ""
        password: ""
    scrape:
      path: /metrics              # scrape path (default: /metrics)
      interval: 15s               # overrides global scrape.interval
      timeout: 5s                 # overrides global scrape.timeout
      basic_auth:                 # fallback credentials if discovery.basic_auth is not set
        username: admin
        password: secret
    extra_labels:                 # injected into every metric from this job
      environment: production
      team: backend
```

### Discovery modes

#### `static` — fixed list of targets

```yaml
discovery:
  mode: static
  targets:
    - 10.0.0.1:8080
    - 10.0.0.2:8080
  basic_auth:          # optional — sent when scraping these targets
    username: admin
    password: secret
```

#### `dns` — A-record lookup

Resolves the hostname on every scrape cycle and appends the configured port.

```yaml
discovery:
  mode: dns
  name: myservice.internal   # hostname to resolve
  port: 9000
  basic_auth:                # optional — sent when scraping resolved targets
    username: admin
    password: secret
```

#### `swarm` — Docker Swarm tasks

Resolves `tasks.<service>` via DNS — the standard Docker Swarm VIP-bypass pattern that returns one IP per running task.

```yaml
discovery:
  mode: swarm
  service: stack_rag         # Swarm service name
  port: 8000
```

#### `file` — Prometheus file_sd JSON

Reads a JSON file in [Prometheus `file_sd_configs` format](https://prometheus.io/docs/prometheus/latest/configuration/configuration/#file_sd_config).

```yaml
discovery:
  mode: file
  path: /etc/prometron/targets.json
```

Example `targets.json`:
```json
[
  {
    "targets": ["10.0.0.1:9100", "10.0.0.2:9100"],
    "labels": {"env": "prod"}
  }
]
```

> **Stale fallback:** for `dns`, `swarm`, and `file` modes, if discovery fails the last successfully resolved target list is used and a warning is logged.

### Full example

```yaml
server:
  port: 9090

logging:
  level: info
  format: json

scrape:
  interval: 15s
  timeout: 5s

jobs:
  - name: rag_workers
    discovery:
      mode: swarm
      service: stack_rag
      port: 8000
    scrape:
      path: /metrics
      interval: 15s
      timeout: 5s
    extra_labels:
      environment: production
      team: backend

  - name: api_servers
    discovery:
      mode: static
      targets:
        - 10.0.0.1:8080
        - 10.0.0.2:8080

  - name: some_dns
    discovery:
      mode: dns
      name: myservice.internal
      port: 9000

  - name: dynamic_targets
    discovery:
      mode: file
      path: /etc/prometron/targets.json
```

---

## HTTP Endpoints

| Endpoint | Method | Description |
|----------|--------|-------------|
| `/metrics` | GET | Merged Prometheus text exposition from all jobs. Add `?job=<name>` to filter by job. Protected by Basic Auth when `server.basic_auth.enabled: true`. |
| `/targets` | GET | JSON list of all jobs and their current targets with health status. |
| `/health` | GET | Always `200 {"status":"ok"}` — liveness probe. |
| `/ready` | GET | `200` if at least one target is healthy, `503` otherwise — readiness probe. |

**`/targets` response example:**
```json
{
  "jobs": [
    {
      "name": "rag_workers",
      "targets": [
        {
          "address": "10.0.0.5:8000",
          "healthy": true,
          "last_scrape": "2024-01-15T12:00:00Z",
          "last_error": null,
          "scrape_duration_ms": 12
        }
      ]
    }
  ]
}
```

---

## Docker

### Build image

```bash
docker build -t prometron:latest .
```

The Dockerfile uses a two-stage build: Go 1.22 Alpine builder → minimal Alpine 3.19 runtime. The binary is statically linked (`CGO_ENABLED=0`).

### Run container

```bash
docker run -p 9090:9090 \
  -v $(pwd)/config.yaml:/etc/prometron/config.yaml:ro \
  prometron:latest
```

### Docker Swarm / Compose

```bash
# Deploy as a Swarm stack (manager node required for Swarm discovery)
docker stack deploy -c docker-compose.yml prometron
```

The included `docker-compose.yml` attaches prometron to two external networks (`monitor-net` and `rag-net`) and pins it to a manager node so it can resolve `tasks.*` DNS names.

---

## CI

GitHub Actions workflow at `.github/workflows/ci.yml` runs on every push and pull request:

| Job | Steps |
|-----|-------|
| **Test & Build** | `go mod download` → `go vet ./...` → `go test -race ./...` → `go build` |
| **Docker Build** | `docker/build-push-action` (build only, no push) with GHA layer cache |

---

## Tests

```bash
# Run all tests
go test ./...

# With race detector (same as CI)
go test -race -count=1 -timeout=60s ./...

# Single package
go test ./scraper/...
go test ./merger/...
go test ./discovery/...
go test ./server/...
```

Test coverage per package:

| Package | What's tested |
|---------|---------------|
| `discovery` | Static list, DNS stale fallback, Swarm stale fallback, file valid/missing/invalid JSON |
| `scraper` | Success, HTTP error, timeout, parallel scrape, Basic Auth |
| `merger` | Label injection, HELP/TYPE deduplication, unhealthy target skipping, empty input |
| `server` | `/health`, `/targets`, `/metrics`, `/metrics?job=`, `/ready`, unhealthy target handling |
