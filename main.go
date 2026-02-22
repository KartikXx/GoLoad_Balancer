package main

import (
	"encoding/json"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/KartikXx/Goload_Balancer/internal/balancer"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

const LbPort = "8080"

const HealthCheckInterval = 10 * time.Second
const DefaultCircuitOpenTimeout = 30 * time.Second

var backendURLs = []string{
	"http://localhost:8081",
	"http://localhost:8082",
	"http://localhost:8083",
}

type addBackendRequest struct {
	URL string `json:"url"`
}

type backendStatus struct {
	URL               string `json:"url"`
	Alive             bool   `json:"alive"`
	ActiveConnections int64  `json:"activeConnections"`
	CircuitState      string `json:"circuitState"`
}

var (
	metricsMu     = &sync.Mutex{}
	requestsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "goloadbalancer_requests_total",
			Help: "Total number of proxied HTTP requests",
		},
		[]string{"backend", "status"},
	)
	proxyErrorsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "goloadbalancer_proxy_errors_total",
			Help: "Total number of proxy errors by backend",
		},
		[]string{"backend"},
	)
	activeConnectionsGauge = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "goloadbalancer_backend_active_connections",
			Help: "Current active connections on each backend",
		},
		[]string{"backend"},
	)
	backendUpGauge = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "goloadbalancer_backend_up",
			Help: "Backend health status (1=up, 0=down)",
		},
		[]string{"backend"},
	)
	circuitStateGauge = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "goloadbalancer_backend_circuit_state",
			Help: "Circuit breaker state (0=closed, 1=half-open, 2=open)",
		},
		[]string{"backend"},
	)
)

func registerMetrics() {
	prometheus.MustRegister(
		requestsTotal,
		proxyErrorsTotal,
		activeConnectionsGauge,
		backendUpGauge,
		circuitStateGauge,
	)
}

func circuitStateValue(state balancer.CircuitState) float64 {
	switch state {
	case balancer.CircuitHalfOpen:
		return 1
	case balancer.CircuitOpen:
		return 2
	default:
		return 0
	}
}

func syncMetrics(pool *balancer.ServerPool) {
	metricsMu.Lock()
	defer metricsMu.Unlock()

	for _, b := range pool.GetBackends() {
		backend := b.URL.String()
		activeConnectionsGauge.WithLabelValues(backend).Set(float64(b.Connections()))
		if b.IsAlive() {
			backendUpGauge.WithLabelValues(backend).Set(1)
		} else {
			backendUpGauge.WithLabelValues(backend).Set(0)
		}
		circuitStateGauge.WithLabelValues(backend).Set(circuitStateValue(b.GetCircuitState()))
	}
}

func addBackendFromURL(pool *balancer.ServerPool, rawURL string) error {
	parsedURL, err := url.Parse(rawURL)
	if err != nil {
		return err
	}

	if parsedURL.Scheme == "" || parsedURL.Host == "" {
		return url.InvalidHostError(rawURL)
	}

	backend := &balancer.Backend{
		URL:         parsedURL,
		OpenTimeout: DefaultCircuitOpenTimeout,
	}
	backend.MarkHealthSuccess()
	pool.AddBackend(backend)
	log.Printf("INFO: Added backend: %s", rawURL)
	return nil
}

func loadBackendsFromConfig(pool *balancer.ServerPool, configPath string) error {
	content, err := os.ReadFile(configPath)
	if err != nil {
		return err
	}

	var configURLs []string
	if err := json.Unmarshal(content, &configURLs); err != nil {
		return err
	}

	for _, rawURL := range configURLs {
		if err := addBackendFromURL(pool, rawURL); err != nil {
			log.Printf("WARN: Skipping invalid backend URL from config %s: %v", rawURL, err)
		}
	}

	return nil
}

func backendAdminHandler(pool *balancer.ServerPool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			statuses := make([]backendStatus, 0)
			for _, b := range pool.GetBackends() {
				statuses = append(statuses, backendStatus{
					URL:               b.URL.String(),
					Alive:             b.IsAlive(),
					ActiveConnections: b.Connections(),
					CircuitState:      string(b.GetCircuitState()),
				})
			}

			w.Header().Set("Content-Type", "application/json")
			if err := json.NewEncoder(w).Encode(statuses); err != nil {
				w.WriteHeader(http.StatusInternalServerError)
			}
		case http.MethodPost:
			var req addBackendRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, "invalid JSON body", http.StatusBadRequest)
				return
			}

			if err := addBackendFromURL(pool, req.URL); err != nil {
				http.Error(w, "invalid backend URL", http.StatusBadRequest)
				return
			}

			w.WriteHeader(http.StatusCreated)
		case http.MethodDelete:
			rawURL := r.URL.Query().Get("url")
			if rawURL == "" {
				http.Error(w, "url query parameter required", http.StatusBadRequest)
				return
			}

			if err := pool.RemoveBackend(rawURL); err != nil {
				http.Error(w, "backend not found", http.StatusNotFound)
				return
			}

			w.WriteHeader(http.StatusNoContent)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	}
}

func reloadConfigHandler(pool *balancer.ServerPool, configPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		if err := loadBackendsFromConfig(pool, configPath); err != nil {
			http.Error(w, "failed to reload config", http.StatusInternalServerError)
			return
		}

		w.WriteHeader(http.StatusNoContent)
	}
}

func main() {
	registerMetrics()

	pool := &balancer.ServerPool{}
	configPath := os.Getenv("BACKENDS_CONFIG")
	if configPath == "" {
		configPath = "backends.json"
	}

	if err := loadBackendsFromConfig(pool, configPath); err != nil {
		log.Printf("INFO: No config loaded from %s: %v", configPath, err)
	}

	for _, rawURL := range backendURLs {
		if err := addBackendFromURL(pool, rawURL); err != nil {
			log.Printf("WARN: Invalid default backend URL: %s, Error: %v", rawURL, err)
		}
	}

	balancer.StartHealthCheckLoop(pool, HealthCheckInterval)
	log.Printf("INFO: Health check started with interval: %v", HealthCheckInterval)
	go func() {
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			syncMetrics(pool)
		}
	}()

	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.Handler())
	mux.HandleFunc("/admin/backends", backendAdminHandler(pool))
	mux.HandleFunc("/admin/reload", reloadConfigHandler(pool, configPath))

	proxyHandler := func(w http.ResponseWriter, r *http.Request) {
		targetBackend := pool.GetLeastConnectionsServer()
		if targetBackend == nil {
			proxyErrorsTotal.WithLabelValues("none").Inc()
			http.Error(w, "no healthy backend available", http.StatusServiceUnavailable)
			return
		}

		targetURL := targetBackend.URL
		targetLabel := targetURL.String()
		targetBackend.IncrementActiveConnections()
		activeConnectionsGauge.WithLabelValues(targetLabel).Set(float64(targetBackend.Connections()))

		proxy := httputil.NewSingleHostReverseProxy(targetURL)
		proxy.ErrorHandler = func(rw http.ResponseWriter, req *http.Request, err error) {
			targetBackend.DecrementActiveConnections()
			targetBackend.MarkProxyFailure(balancer.DefaultFailureThreshold)
			activeConnectionsGauge.WithLabelValues(targetLabel).Set(float64(targetBackend.Connections()))
			proxyErrorsTotal.WithLabelValues(targetLabel).Inc()
			log.Printf("ERROR: Proxy failed for request to %s: %v", targetURL.Host, err)
			http.Error(rw, "502 Bad Gateway: backend request failed", http.StatusBadGateway)
		}
		proxy.ModifyResponse = func(resp *http.Response) error {
			targetBackend.DecrementActiveConnections()
			targetBackend.MarkProxySuccess()
			activeConnectionsGauge.WithLabelValues(targetLabel).Set(float64(targetBackend.Connections()))
			requestsTotal.WithLabelValues(targetLabel, strconv.Itoa(resp.StatusCode)).Inc()
			return nil
		}

		r.Header.Set("X-Forwarded-For", r.RemoteAddr)
		r.Header.Set("X-Forwarded-Host", r.Host)
		r.Host = targetURL.Host
		proxy.ServeHTTP(w, r)
	}
	mux.HandleFunc("/", proxyHandler)

	log.Printf("INFO: Starting Load Balancer on port %s", LbPort)
	if err := http.ListenAndServe(":"+LbPort, mux); err != nil {
		log.Fatalf("Failed to start server: %v", err)
		os.Exit(1)
	}
}
