package monitoring

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func render(t *testing.T, m *Metrics) string {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	rec := httptest.NewRecorder()
	m.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /metrics = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain; version=0.0.4") {
		t.Fatalf("Content-Type = %q, want Prometheus text format", ct)
	}
	return rec.Body.String()
}

func run(t *testing.T, m *Metrics, path string, status int) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	rec := httptest.NewRecorder()
	m.Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
	})).ServeHTTP(rec, req)
}

func expectLine(t *testing.T, body, line string) {
	t.Helper()
	if !strings.Contains(body, line+"\n") {
		t.Fatalf("metrics output does not contain %q:\n%s", line, body)
	}
}

func TestMiddlewareCountsStatusGroups(t *testing.T) {
	m := New()

	run(t, m, "/api/test/all", http.StatusOK)
	run(t, m, "/api/test/all", http.StatusCreated)
	run(t, m, "/api/test/admin", http.StatusNotFound)
	run(t, m, "/api/test/user", http.StatusInternalServerError)
	run(t, m, "/api/test/user", http.StatusUnauthorized)

	body := render(t, m)
	expectLine(t, body, `auth_http_requests_total{status_group="2xx"} 2`)
	expectLine(t, body, `auth_http_requests_total{status_group="3xx"} 0`)
	expectLine(t, body, `auth_http_requests_total{status_group="4xx"} 2`)
	expectLine(t, body, `auth_http_requests_total{status_group="5xx"} 1`)
}

func TestMetricsScrapeIsNotCounted(t *testing.T) {
	m := New()

	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	rec := httptest.NewRecorder()
	m.Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})).ServeHTTP(rec, req)

	body := render(t, m)
	expectLine(t, body, `auth_http_requests_total{status_group="2xx"} 0`)
}

func TestRequestsInProgressTracksActiveHandlers(t *testing.T) {
	m := New()
	started := make(chan struct{})
	release := make(chan struct{})

	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		<-release
		w.WriteHeader(http.StatusOK)
	})

	done := make(chan struct{})
	go func() {
		defer close(done)
		req := httptest.NewRequest(http.MethodGet, "/api/test/all", nil)
		m.Middleware(handler).ServeHTTP(httptest.NewRecorder(), req)
	}()

	<-started
	expectLine(t, render(t, m), "auth_http_requests_in_progress 1")

	close(release)
	<-done

	expectLine(t, render(t, m), "auth_http_requests_in_progress 0")
	expectLine(t, render(t, m), `auth_http_requests_total{status_group="2xx"} 1`)
}

func TestDurationAndRevisionAreExported(t *testing.T) {
	m := New()
	revision := "e715a9c" + strings.Repeat("0", 33)
	m.SetRevision(revision)

	run(t, m, "/health", http.StatusOK)

	body := render(t, m)
	expectLine(t, body, "# TYPE auth_http_request_duration_seconds_total counter")
	if !strings.Contains(body, "auth_http_request_duration_seconds_total ") {
		t.Fatalf("duration metric is missing:\n%s", body)
	}
	expectLine(t, body, `auth_build_info{revision="`+revision+`"} 1`)
	expectLine(t, body, "# TYPE auth_process_uptime_seconds gauge")
}

func TestMetricsRejectsNonGET(t *testing.T) {
	m := New()
	req := httptest.NewRequest(http.MethodPost, "/metrics", nil)
	rec := httptest.NewRecorder()

	m.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /metrics = %d, want 405", rec.Code)
	}
}

func TestGroupOf(t *testing.T) {
	cases := map[int]string{
		199: "2xx",
		200: "2xx",
		301: "3xx",
		404: "4xx",
		499: "4xx",
		500: "5xx",
		503: "5xx",
	}
	for status, want := range cases {
		if got := groupOf(status); got != want {
			t.Errorf("groupOf(%d) = %q, want %q", status, got, want)
		}
	}
}
