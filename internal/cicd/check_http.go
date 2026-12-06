// Package cicd содержит HTTP-проверки развёрнутого приложения и логику
// выката ревизий, которую использует конвейер GitHub Actions.
package cicd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// CheckFailed — ошибка проверки развёрнутого окружения.
type CheckFailed struct {
	Message string
}

func (e *CheckFailed) Error() string {
	return e.Message
}

func failed(format string, args ...any) error {
	return &CheckFailed{Message: fmt.Sprintf(format, args...)}
}

// HTTPDoer позволяет подменять транспорт в тестах.
type HTTPDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

// Client выполняет HTTP-проверки по HTTPS-адресу окружения.
type Client struct {
	HTTP  HTTPDoer
	Agent string
}

// NewClient создаёт клиент с таймаутом 20 секунд на запрос.
func NewClient() *Client {
	return &Client{
		HTTP:  &http.Client{Timeout: 20 * time.Second},
		Agent: "lab5-go-ci/1.0",
	}
}

// Response — ответ развёрнутого приложения.
type Response struct {
	Status int
	Header http.Header
	Body   string
}

// Get выполняет GET-запрос и возвращает ответ с любым кодом статуса.
func (c *Client) Get(origin, path, token string) (Response, error) {
	req, err := http.NewRequest(http.MethodGet, strings.TrimRight(origin, "/")+path, nil)
	if err != nil {
		return Response{}, failed("invalid request: %v", err)
	}
	if c.Agent != "" {
		req.Header.Set("User-Agent", c.Agent)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return Response{}, fmt.Errorf("%s: %w", path, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return Response{}, fmt.Errorf("%s: %w", path, err)
	}

	return Response{Status: resp.StatusCode, Header: resp.Header, Body: string(body)}, nil
}

// Expect выполняет GET-запрос и требует ожидаемого кода статуса.
func (c *Client) Expect(origin, path, token string, status int) (Response, error) {
	got, err := c.Get(origin, path, token)
	if err != nil {
		return Response{}, err
	}
	if got.Status != status {
		return Response{}, failed("%s: expected HTTP %d, received %d", path, status, got.Status)
	}
	return got, nil
}

// HealthRevision возвращает SHA из заголовка X-App-Revision живого /health.
func (c *Client) HealthRevision(origin string) (string, error) {
	got, err := c.Expect(origin, "/health", "", http.StatusOK)
	if err != nil {
		return "", err
	}

	var readiness map[string]any
	if err := json.Unmarshal([]byte(got.Body), &readiness); err != nil {
		return "", failed("/health: invalid readiness response")
	}
	status, _ := readiness["status"].(string)
	if status != "ok" {
		return "", failed("/health: invalid readiness response")
	}

	return got.Header.Get("X-App-Revision"), nil
}

// CheckRelease проверяет, что по адресу работает нужная ревизия,
// защищённый маршрут закрыт без токена, а метрики отдаются.
func (c *Client) CheckRelease(origin, revision string) error {
	deployed, err := c.HealthRevision(origin)
	if err != nil {
		return err
	}
	if deployed != revision {
		return failed("/health: revision has not been deployed")
	}

	guarded, err := c.Expect(origin, "/api/test/user", "", http.StatusUnauthorized)
	if err != nil {
		return err
	}
	var body struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal([]byte(guarded.Body), &body); err != nil {
		return failed("/api/test/user: invalid error response")
	}
	if body.Error != "NO_TOKEN" {
		return failed("/api/test/user: Bearer guard is unavailable")
	}

	metrics, err := c.Expect(origin, "/metrics", "", http.StatusOK)
	if err != nil {
		return err
	}
	if !strings.Contains(metrics.Body, `auth_http_requests_total{status_group="5xx"} `) {
		return failed("/metrics: error counter is unavailable")
	}

	return nil
}

// PostJSON выполняет POST с JSON-телом и возвращает декодированный ответ.
func (c *Client) PostJSON(origin, path string, payload any, token string) (Response, map[string]any, error) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return Response{}, nil, fmt.Errorf("%s: %w", path, err)
	}

	req, err := http.NewRequest(http.MethodPost, strings.TrimRight(origin, "/")+path, bytes.NewReader(encoded))
	if err != nil {
		return Response{}, nil, failed("invalid request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if c.Agent != "" {
		req.Header.Set("User-Agent", c.Agent)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return Response{}, nil, fmt.Errorf("%s: %w", path, err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return Response{}, nil, fmt.Errorf("%s: %w", path, err)
	}

	result := Response{Status: resp.StatusCode, Header: resp.Header, Body: string(raw)}
	var decoded map[string]any
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &decoded); err != nil {
			return result, nil, fmt.Errorf("%s: %w", path, err)
		}
	}
	return result, decoded, nil
}
