// Package httpcheck provides the HTTP smoke checks shared by the integration
// tests and the production deploy verification.
package httpcheck

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// CheckFailed signals that an expected HTTP contract was violated.
type CheckFailed struct {
	Message string
}

func (e *CheckFailed) Error() string { return e.Message }

func fail(format string, args ...any) error {
	return &CheckFailed{Message: fmt.Sprintf(format, args...)}
}

// Options describes an optional JSON payload and bearer token of a request.
type Options struct {
	Payload any
	Token   string
}

var client = &http.Client{Timeout: 20 * time.Second}

// Request performs one HTTP call and returns status, headers and body.
func Request(method, url string, opts Options) (int, http.Header, string, error) {
	var body io.Reader
	headers := map[string]string{"User-Agent": "lab5-auth-go/1.0"}
	if opts.Payload != nil {
		encoded, err := json.Marshal(opts.Payload)
		if err != nil {
			return 0, nil, "", err
		}
		body = bytes.NewReader(encoded)
		headers["Content-Type"] = "application/json"
	}
	if opts.Token != "" {
		headers["Authorization"] = "Bearer " + opts.Token
	}

	req, err := http.NewRequest(method, url, body)
	if err != nil {
		return 0, nil, "", err
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}

	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, "", err
	}
	defer resp.Body.Close()

	payload, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, "", err
	}
	return resp.StatusCode, resp.Header, string(payload), nil
}

// Expect performs a GET and fails unless the status matches.
func Expect(origin, path string, wantStatus int, opts Options) (http.Header, string, error) {
	status, header, body, err := Request(http.MethodGet, origin+path, opts)
	if err != nil {
		return nil, "", err
	}
	if status != wantStatus {
		return nil, "", fail("%s: expected HTTP %d, received %d", path, wantStatus, status)
	}
	return header, body, nil
}

// HealthRevision returns the X-App-Revision header advertised by /health.
func HealthRevision(origin string) (string, error) {
	header, body, err := Expect(origin, "/health", http.StatusOK, Options{})
	if err != nil {
		return "", err
	}
	var payload map[string]string
	if err := json.Unmarshal([]byte(body), &payload); err != nil || payload["status"] != "ok" {
		return "", fail("/health: invalid readiness response: %s", strings.TrimSpace(body))
	}
	return header.Get("X-App-Revision"), nil
}

// CheckRelease verifies that the requested revision is live, that the Bearer
// guard answers on a protected route and that the metrics endpoint works.
func CheckRelease(origin, revision string) error {
	if revision == "" {
		return fail("revision is empty")
	}

	live, err := HealthRevision(origin)
	if err != nil {
		return err
	}
	if live != revision {
		return fail("/health: revision has not been deployed (live %q, want %q)", live, revision)
	}

	_, body, err := Expect(origin, "/api/test/user", http.StatusUnauthorized, Options{})
	if err != nil {
		return err
	}
	var guard map[string]any
	if err := json.Unmarshal([]byte(body), &guard); err != nil || guard["error"] != "NO_TOKEN" {
		return fail("/api/test/user: Bearer guard is unavailable: %s", strings.TrimSpace(body))
	}

	_, metrics, err := Expect(origin, "/metrics", http.StatusOK, Options{})
	if err != nil {
		return err
	}
	if !strings.Contains(metrics, `auth_http_requests_total{status_group="5xx"} `) {
		return fail("/metrics: error counter is unavailable")
	}
	return nil
}
