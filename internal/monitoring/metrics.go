// Package monitoring exposes Prometheus-style HTTP counters used to watch
// error rates and load during the staging and production demonstrations.
package monitoring

import (
	"fmt"
	"net/http"
	"sync"
	"time"
)

var statusGroups = [...]string{"2xx", "3xx", "4xx", "5xx"}

// Metrics aggregates request counters of a single server process.
type Metrics struct {
	mu            sync.Mutex
	requests      map[string]uint64
	durationTotal float64
	inProgress    int64
}

func New() *Metrics {
	return &Metrics{requests: make(map[string]uint64, len(statusGroups))}
}

// Middleware counts every response except the /metrics scrape itself,
// which would otherwise grow on each poll.
func (m *Metrics) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/metrics" {
			next.ServeHTTP(w, r)
			return
		}

		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		started := time.Now()
		m.begin()
		defer func() { m.end(time.Since(started), sw.status) }()

		next.ServeHTTP(sw, r)
	})
}

func (m *Metrics) begin() {
	m.mu.Lock()
	m.inProgress++
	m.mu.Unlock()
}

func (m *Metrics) end(elapsed time.Duration, status int) {
	group := fmt.Sprintf("%dxx", status/100)
	if status/100 < 2 || status/100 > 5 {
		group = "5xx"
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.inProgress--
	m.requests[group]++
	m.durationTotal += elapsed.Seconds()
}

// Handler serves the Prometheus text exposition format.
func (m *Metrics) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		counts := make(map[string]uint64, len(statusGroups))
		for _, group := range statusGroups {
			counts[group] = m.requests[group]
		}
		duration := m.durationTotal
		inProgress := m.inProgress
		m.mu.Unlock()

		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		fmt.Fprintln(w, "# TYPE auth_http_requests_total counter")
		for _, group := range statusGroups {
			fmt.Fprintf(w, "auth_http_requests_total{status_group=%q} %d\n", group, counts[group])
		}
		fmt.Fprintln(w, "# TYPE auth_http_request_duration_seconds_total counter")
		fmt.Fprintf(w, "auth_http_request_duration_seconds_total %.6f\n", duration)
		fmt.Fprintln(w, "# TYPE auth_http_requests_in_progress gauge")
		fmt.Fprintf(w, "auth_http_requests_in_progress %d\n", inProgress)
	})
}

// Count returns the counter of one status group. Exported for tests.
func (m *Metrics) Count(group string) uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.requests[group]
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}
