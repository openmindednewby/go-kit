package telemetry

import (
	"fmt"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/openmindednewby/go-kit/clock"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

const (
	unmatchedRoute = "unmatched"
	otherMethod    = "_OTHER"
)

// Metrics is a Prometheus registry owned by one service, with the HTTP server duration histogram.
type Metrics struct {
	registry *prometheus.Registry
	duration *prometheus.HistogramVec
}

// NewMetrics returns a registry with Go, process and http_server_request_duration_seconds metrics.
func NewMetrics() *Metrics {
	registry := prometheus.NewRegistry()
	duration := prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "http_server_request_duration_seconds",
		Help:    "Duration of HTTP server requests.",
		Buckets: prometheus.DefBuckets,
	}, []string{"http_request_method", "http_route", "http_response_status_code"})
	registry.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}), duration)
	return &Metrics{registry: registry, duration: duration}
}

// Handler serves the registry in the Prometheus text format.
func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{Registry: m.registry})
}

// Register adds a service collector to the registry, so the same Handler serves it on /metrics; an unbounded label is refused.
func (m *Metrics) Register(c prometheus.Collector) error {
	if err := checkLabels(c); err != nil {
		return err
	}
	if err := m.registry.Register(c); err != nil {
		return fmt.Errorf("telemetry: register collector: %w", err)
	}
	return nil
}

// HTTP wraps a handler with one server span and one duration observation per request.
func HTTP(logger *slog.Logger, metrics *Metrics) func(http.Handler) http.Handler {
	clk := clock.System{}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			started := clk.Now()
			method := normalizeMethod(r.Method)
			ctx, end := Start(r.Context(), logger, "HTTP "+method, map[string]string{"http.request.method": method})
			status := &statusWriter{ResponseWriter: w, status: http.StatusOK}
			routed := r.WithContext(ctx)
			next.ServeHTTP(status, routed)
			end()
			route := routed.Pattern
			if route == "" {
				route = unmatchedRoute
			}
			metrics.duration.WithLabelValues(method, route, strconv.Itoa(status.status)).Observe(clk.Now().Sub(started).Seconds())
		})
	}
}

func normalizeMethod(method string) string {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodConnect, http.MethodOptions, http.MethodTrace:
		return method
	default:
		return otherMethod
	}
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (s *statusWriter) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusWriter) Unwrap() http.ResponseWriter { return s.ResponseWriter }
