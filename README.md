# GoLoad Balancer

GoLoad Balancer is a simple HTTP load balancer written in Go.

In plain terms, it sits in front of multiple backend servers and forwards each incoming request to one healthy backend. This helps distribute traffic and avoid sending users to a server that is down.

## What this project includes

- Least-connections load balancing (sends traffic to the backend with the fewest active requests)
- Health checks (periodically checks `/health` on each backend)
- Circuit breaker (temporarily avoids unstable backends after repeated failures)
- Prometheus metrics (`/metrics` endpoint)
- Dynamic backend config (add/remove/reload backends while running)
- Benchmark results for key balancing logic

## Project structure

```text
.
├── go.mod
├── go.sum
├── main.go
├── backends.json
├── BENCHMARK_RESULTS.md
├── internal/
│   └── balancer/
│       ├── serverpool.go
│       ├── healthCheck.go
│       └── serverpool_benchmark_test.go
└── server/
    └── main.go
```

### What each file does

- `main.go`: Starts the load balancer server, routes requests, exposes admin and metrics endpoints.
- `backends.json`: Optional backend list loaded at startup/reload.
- `internal/balancer/serverpool.go`: Core backend and pool logic (least-connections, circuit states, add/remove backends).
- `internal/balancer/healthCheck.go`: Background health-check loop.
- `internal/balancer/serverpool_benchmark_test.go`: Benchmark tests for balancing and circuit availability checks.
- `server/main.go`: Simple backend app used for local testing.
- `BENCHMARK_RESULTS.md`: Latest benchmark output snapshot.

## How it works (layman version)

1. The load balancer starts on port `8080`.
2. It keeps a list of backend servers (from `backends.json` and defaults in code).
3. Every few seconds, it asks each backend: "Are you healthy?" by calling `/health`.
4. For each user request:
   - It picks the healthy backend with the least active connections.
   - It forwards the request there.
   - It tracks success/failure and updates backend state.
5. If a backend fails repeatedly, its circuit opens and traffic is temporarily blocked to that backend.
6. After a timeout, that backend is tried again (half-open). If it succeeds, it returns to normal.

## Run locally

### 1) Start backend servers

Open separate terminals:

```bash
PORT=8081 go run ./server
PORT=8082 go run ./server
PORT=8083 go run ./server
```

### 2) Start load balancer

```bash
go run .
```

Or run the built binary:

```bash
./Goload_Balancer
```

### 3) Test request routing

```bash
curl http://localhost:8080/
```

## Dynamic backend management

### List backends

```bash
curl http://localhost:8080/admin/backends
```

### Add backend

```bash
curl -X POST http://localhost:8080/admin/backends \
  -H "Content-Type: application/json" \
  -d '{"url":"http://localhost:8084"}'
```

### Remove backend

```bash
curl -X DELETE "http://localhost:8080/admin/backends?url=http://localhost:8084"
```

### Reload from config file

```bash
curl -X POST http://localhost:8080/admin/reload
```

You can set custom config path with:

```bash
BACKENDS_CONFIG=/path/to/backends.json go run .
```

## Metrics

Prometheus metrics are exposed at:

- `http://localhost:8080/metrics`

Examples tracked:

- total proxied requests by backend/status
- proxy errors by backend
- active connections per backend
- backend up/down state
- circuit breaker state

## Benchmarks

Run benchmarks:

```bash
go test -bench=. -benchmem ./internal/balancer -run=^$
```

See saved output in `BENCHMARK_RESULTS.md`.

## Notes

- If all backends are down, the load balancer returns `503 Service Unavailable`.
- This project is designed to be simple, readable, and easy to extend.
