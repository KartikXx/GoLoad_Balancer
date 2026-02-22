package balancer

import (
	"net/url"
	"strconv"
	"testing"
	"time"
)

func BenchmarkGetLeastConnectionsServer(b *testing.B) {
	pool := &ServerPool{}

	for i := 0; i < 32; i++ {
		targetURL, err := url.Parse("http://localhost:" + strconv.Itoa(9000+i))
		if err != nil {
			b.Fatal(err)
		}

		backend := &Backend{
			URL:         targetURL,
			OpenTimeout: 30 * time.Second,
		}
		backend.MarkHealthSuccess()
		for n := 0; n < i%5; n++ {
			backend.IncrementActiveConnections()
		}
		pool.AddBackend(backend)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		selected := pool.GetLeastConnectionsServer()
		if selected == nil {
			b.Fatal("expected backend, got nil")
		}
	}
}

func BenchmarkCircuitBreakerAvailabilityCheck(b *testing.B) {
	targetURL, err := url.Parse("http://localhost:8081")
	if err != nil {
		b.Fatal(err)
	}

	backend := &Backend{
		URL:         targetURL,
		OpenTimeout: 10 * time.Millisecond,
	}
	backend.MarkHealthSuccess()
	backend.MarkProxyFailure(1)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = backend.IsAvailable()
	}
}
