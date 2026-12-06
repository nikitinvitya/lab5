package cicd

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeApp — минимальное окружение, которое эмулирует развёрнутое приложение.
type fakeApp struct {
	revision   string
	unhealthy  bool
	guarded    bool
	guardError string
	metrics    string
}

func (f *fakeApp) serve(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		if f.revision != "" {
			w.Header().Set("X-App-Revision", f.revision)
		}
		if f.unhealthy {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"status":"unavailable"}`))
			return
		}
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})

	mux.HandleFunc("GET /api/test/user", func(w http.ResponseWriter, _ *http.Request) {
		if f.guarded {
			code := f.guardError
			if code == "" {
				code = "NO_TOKEN"
			}
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"` + code + `"}`))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"message":"Test User lab5."}`))
	})

	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(f.metrics))
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

const healthyMetrics = `# TYPE auth_http_requests_total counter
auth_http_requests_total{status_group="2xx"} 7
auth_http_requests_total{status_group="5xx"} 0
`

func TestHealthRevisionReturnsHeader(t *testing.T) {
	app := &fakeApp{revision: "a" + strings.Repeat("b", 39), metrics: healthyMetrics}
	server := app.serve(t)

	revision, err := NewClient().HealthRevision(server.URL)
	if err != nil {
		t.Fatalf("HealthRevision: %v", err)
	}
	if revision != app.revision {
		t.Errorf("revision = %q, want %q", revision, app.revision)
	}
}

func TestHealthRevisionAcceptsAdditionalFields(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-App-Revision", "abc")
		_, _ = w.Write([]byte(`{"status":"ok","database":"ok"}`))
	}))
	defer server.Close()

	revision, err := NewClient().HealthRevision(server.URL)
	if err != nil {
		t.Fatalf("HealthRevision: %v", err)
	}
	if revision != "abc" {
		t.Errorf("revision = %q, want abc", revision)
	}
}

func TestHealthRevisionRejectsUnhealthyResponses(t *testing.T) {
	cases := map[string]string{
		"unavailable": `{"status":"unavailable"}`,
		"error":       `{"status":"error"}`,
		"empty":       `{}`,
		"not object":  `[]`,
		"broken json": `{`,
	}

	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(body))
			}))
			defer server.Close()

			if _, err := NewClient().HealthRevision(server.URL); err == nil {
				t.Fatal("expected an error for an unhealthy readiness response")
			} else if !strings.Contains(err.Error(), "invalid readiness response") {
				t.Errorf("err = %v, want invalid readiness response", err)
			}
		})
	}
}

func TestExpectReportsStatusMismatch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"status":"unavailable"}`))
	}))
	defer server.Close()

	_, err := NewClient().Expect(server.URL, "/health", "", http.StatusOK)
	if err == nil {
		t.Fatal("expected an error for a status mismatch")
	}
	if !strings.Contains(err.Error(), "expected HTTP 200, received 503") {
		t.Errorf("err = %v, want a status mismatch message", err)
	}
}

func TestExpectReportsTransportError(t *testing.T) {
	_, err := NewClient().Expect("http://127.0.0.1:1", "/health", "", http.StatusOK)
	if err == nil {
		t.Fatal("expected an error when the service is unreachable")
	}
}

func TestCheckReleasePassesForHealthyRevision(t *testing.T) {
	revision := "c" + strings.Repeat("d", 39)
	app := &fakeApp{revision: revision, guarded: true, metrics: healthyMetrics}
	server := app.serve(t)

	if err := NewClient().CheckRelease(server.URL, revision); err != nil {
		t.Fatalf("CheckRelease: %v", err)
	}
}

func TestCheckReleaseDetectsWrongRevision(t *testing.T) {
	app := &fakeApp{revision: "a" + strings.Repeat("a", 39), guarded: true, metrics: healthyMetrics}
	server := app.serve(t)

	err := NewClient().CheckRelease(server.URL, "b"+strings.Repeat("b", 39))
	if err == nil {
		t.Fatal("expected an error for a revision mismatch")
	}
	if !strings.Contains(err.Error(), "revision has not been deployed") {
		t.Errorf("err = %v, want a revision mismatch", err)
	}
}

func TestCheckReleaseDetectsUnprotectedRoute(t *testing.T) {
	revision := "e" + strings.Repeat("f", 39)
	app := &fakeApp{revision: revision, guarded: false, metrics: healthyMetrics}
	server := app.serve(t)

	err := NewClient().CheckRelease(server.URL, revision)
	if err == nil {
		t.Fatal("expected an error when the protected route is open")
	}
	if !strings.Contains(err.Error(), "expected HTTP 401, received 200") {
		t.Errorf("err = %v, want a status mismatch for the open route", err)
	}
}

func TestCheckReleaseDetectsWrongGuardError(t *testing.T) {
	revision := "9" + strings.Repeat("8", 39)
	app := &fakeApp{revision: revision, guarded: true, guardError: "TOKEN_INVALID", metrics: healthyMetrics}
	server := app.serve(t)

	err := NewClient().CheckRelease(server.URL, revision)
	if err == nil {
		t.Fatal("expected an error when the guard reports an unexpected code")
	}
	if !strings.Contains(err.Error(), "Bearer guard is unavailable") {
		t.Errorf("err = %v, want a Bearer guard failure", err)
	}
}

func TestCheckReleaseDetectsMissingMetrics(t *testing.T) {
	revision := "1" + strings.Repeat("2", 39)
	app := &fakeApp{revision: revision, guarded: true, metrics: "auth_up 1\n"}
	server := app.serve(t)

	err := NewClient().CheckRelease(server.URL, revision)
	if err == nil {
		t.Fatal("expected an error when metrics are missing")
	}
	if !strings.Contains(err.Error(), "error counter is unavailable") {
		t.Errorf("err = %v, want a metrics failure", err)
	}
}

func TestCheckFailedIsARuntimeError(t *testing.T) {
	var err error = failed("boom")
	var target *CheckFailed
	if !errors.As(err, &target) || target.Message != "boom" {
		t.Fatalf("failed() must produce *CheckFailed, got %v", err)
	}
}
