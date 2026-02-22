package balancer

import (
	"errors"
	"net/url"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

type CircuitState string

const (
	CircuitClosed   CircuitState = "closed"
	CircuitOpen     CircuitState = "open"
	CircuitHalfOpen CircuitState = "half-open"
)

type Backend struct {
	URL               *url.URL
	mu                sync.RWMutex
	isAlive           bool
	ActiveConnections int64
	ConsecutiveFails  int
	CircuitState      CircuitState
	OpenedAt          time.Time
	OpenTimeout       time.Duration
}

func (b *Backend) Setalive(alive bool) {
	b.mu.Lock()
	b.isAlive = alive
	if alive {
		if b.CircuitState != CircuitClosed {
			b.CircuitState = CircuitClosed
		}
		b.ConsecutiveFails = 0
	} else {
		b.ConsecutiveFails++
	}
	b.mu.Unlock()
}

func (b *Backend) IsAlive() bool {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.isAlive
}

func (b *Backend) GetCircuitState() CircuitState {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.CircuitState
}

func (b *Backend) IsAvailable() bool {
	b.mu.Lock()
	defer b.mu.Unlock()

	if !b.isAlive {
		return false
	}

	if b.CircuitState == CircuitOpen {
		if b.OpenTimeout > 0 && time.Since(b.OpenedAt) >= b.OpenTimeout {
			b.CircuitState = CircuitHalfOpen
			return true
		}
		return false
	}

	return true
}

func (b *Backend) MarkProxyFailure(failureThreshold int) {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.ConsecutiveFails++
	b.isAlive = false

	if b.ConsecutiveFails >= failureThreshold {
		b.CircuitState = CircuitOpen
		b.OpenedAt = time.Now()
	}
}

func (b *Backend) MarkHealthFailure(failureThreshold int) {
	b.MarkProxyFailure(failureThreshold)
}

func (b *Backend) MarkProxySuccess() {
	b.mu.Lock()
	b.isAlive = true
	b.ConsecutiveFails = 0
	b.CircuitState = CircuitClosed
	b.mu.Unlock()
}

func (b *Backend) MarkHealthSuccess() {
	b.MarkProxySuccess()
}

func (b *Backend) Connections() int64 {
	return atomic.LoadInt64(&b.ActiveConnections)
}

type ServerPool struct {
	mu       sync.RWMutex
	backends []*Backend
}

func (s *ServerPool) AddBackend(backend *Backend) {
	s.mu.Lock()
	for _, b := range s.backends {
		if b.URL.String() == backend.URL.String() {
			s.mu.Unlock()
			return
		}
	}
	s.backends = append(s.backends, backend)
	s.mu.Unlock()
}

func (s *ServerPool) RemoveBackend(rawURL string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i, b := range s.backends {
		if b.URL.String() == rawURL {
			s.backends = append(s.backends[:i], s.backends[i+1:]...)
			return nil
		}
	}

	return errors.New("backend not found")
}

func (s *ServerPool) GetBackends() []*Backend {
	s.mu.RLock()
	defer s.mu.RUnlock()

	snapshot := make([]*Backend, len(s.backends))
	copy(snapshot, s.backends)
	return snapshot
}

func (s *ServerPool) GetLeastConnectionsServer() *Backend {
	backends := s.GetBackends()
	if len(backends) == 0 {
		return nil
	}

	available := make([]*Backend, 0, len(backends))
	for _, backend := range backends {
		if backend.IsAvailable() {
			available = append(available, backend)
		}
	}

	if len(available) == 0 {
		return nil
	}

	sort.Slice(available, func(i, j int) bool {
		left := available[i].Connections()
		right := available[j].Connections()
		if left == right {
			return available[i].URL.String() < available[j].URL.String()
		}
		return left < right
	})

	return available[0]
}

func (b *Backend) IncrementActiveConnections() {
	atomic.AddInt64(&b.ActiveConnections, 1)
}

func (b *Backend) DecrementActiveConnections() {
	atomic.AddInt64(&b.ActiveConnections, -1)
}
