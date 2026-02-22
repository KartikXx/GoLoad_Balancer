# Benchmark Results

Date: 2026-02-23  
Command: `go test -bench=. -benchmem ./internal/balancer -run=^$`

Environment:

- OS: linux
- Arch: amd64
- CPU: Intel(R) Core(TM) i5-9300H CPU @ 2.40GHz

## Results

```text
BenchmarkGetLeastConnectionsServer-8               50488             24123 ns/op    4472 B/op        126 allocs/op
BenchmarkCircuitBreakerAvailabilityCheck-8      27731808                42.79 ns/op            0 B/op          0 allocs/op
```

## Notes

- `BenchmarkGetLeastConnectionsServer` currently allocates due to slice filtering + sorting per request.
- `BenchmarkCircuitBreakerAvailabilityCheck` is lock-bound and allocation-free.
