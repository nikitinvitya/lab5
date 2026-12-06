// Package monitoring собирает базовые показатели HTTP-слоя и отдаёт их
// в формате Prometheus text exposition (/metrics).
package monitoring

import (
	"fmt"
	"net/http"
	"sync"
	"time"
)

// statusGroups — группы кодов ответов, которые считает мониторинг.
var statusGroups = []string{"2xx", "3xx", "4xx", "5xx"}

// Metrics — потокобезопасный счётчик запросов приложения.
type Metrics struct {
	mu          sync.Mutex
	requests    map[string]uint64
	duration    float64
	inProgress  int
	revision    string
	startedAt   time.Time
	startReason string
}

// New создаёт пустой счётчик.
func New() *Metrics {
	return &Metrics{
		requests:    make(map[string]uint64, len(statusGroups)),
		startedAt:   time.Now(),
		startReason: "start",
	}
}

// SetRevision фиксирует Git SHA, который обслуживает процесс: он попадает
// в метрику build_info, чтобы на графике было видно, какая версия работает.
func (m *Metrics) SetRevision(revision string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.revision = revision
}

// Middleware считает каждый запрос, кроме самого /metrics,
// чтобы scrape не увеличивал собственные счётчики.
func (m *Metrics) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/metrics" {
			next.ServeHTTP(w, r)
			return
		}

		started := time.Now()

		m.mu.Lock()
		m.inProgress++
		m.mu.Unlock()

		capture := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		defer func() {
			elapsed := time.Since(started)

			m.mu.Lock()
			defer m.mu.Unlock()
			m.requests[groupOf(capture.status)]++
			m.duration += elapsed.Seconds()
			m.inProgress--
		}()

		next.ServeHTTP(capture, r)
	})
}

// ServeHTTP отдаёт метрики в текстовом формате Prometheus.
func (m *Metrics) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.WriteHeader(http.StatusOK)

	write := func(format string, args ...any) {
		_, _ = fmt.Fprintf(w, format, args...)
	}

	write("# TYPE auth_http_requests_total counter\n")
	for _, group := range statusGroups {
		write("auth_http_requests_total{status_group=%q} %d\n", group, m.requests[group])
	}
	write("# TYPE auth_http_request_duration_seconds_total counter\n")
	write("auth_http_request_duration_seconds_total %.6f\n", m.duration)
	write("# TYPE auth_http_requests_in_progress gauge\n")
	write("auth_http_requests_in_progress %d\n", m.inProgress)
	write("# TYPE auth_build_info gauge\n")
	write("auth_build_info{revision=%q} 1\n", m.revision)
	write("# TYPE auth_process_uptime_seconds gauge\n")
	write("auth_process_uptime_seconds %.0f\n", time.Since(m.startedAt).Seconds())
}

// groupOf сводит код ответа к группе status_group.
func groupOf(status int) string {
	switch {
	case status >= 500:
		return "5xx"
	case status >= 400:
		return "4xx"
	case status >= 300:
		return "3xx"
	default:
		return "2xx"
	}
}

// statusRecorder запоминает код ответа, не мешая записи в него.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}
