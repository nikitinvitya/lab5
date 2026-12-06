// Команда демонстрации: регистрация, вход, защищённый запрос, refresh и выход.
//
// go run ./cmd/demo --base-url http://localhost:8080
package main

import (
	"crypto/rand"
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/nikitsinviktar/web_service/lab5/internal/cicd"
)

func main() {
	baseURL := flag.String("base-url", "http://localhost:8080", "address of the running application")
	flag.Parse()

	if err := run(*baseURL); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(base string) error {
	client := cicd.NewClient()

	health, err := client.Get(base, "/health", "")
	if err != nil {
		return err
	}
	if err := expect(health, "GET /health", 200); err != nil {
		return err
	}
	fmt.Printf("[1/6] /health: %s\n", oneLine(health.Body))

	username := "demo-" + randomHex(4)
	password := "Demo-password-123!"

	signup, _, err := client.PostJSON(base, "/api/auth/signup", map[string]any{
		"username": username,
		"email":    username + "@example.com",
		"password": password,
	}, "")
	if err != nil {
		return err
	}
	if err := expect(signup, "POST /api/auth/signup", 201); err != nil {
		return err
	}
	fmt.Printf("[2/6] регистрация: %s\n", username)

	signin, tokens, err := client.PostJSON(base, "/api/auth/signin", map[string]any{
		"username": username, "password": password,
	}, "")
	if err != nil {
		return err
	}
	if err := expect(signin, "POST /api/auth/signin", 200); err != nil {
		return err
	}
	accessToken, _ := tokens["accessToken"].(string)
	refreshToken, _ := tokens["refreshToken"].(string)
	if accessToken == "" || refreshToken == "" {
		return fmt.Errorf("signin: expected both tokens, got %s", signin.Body)
	}
	fmt.Println("[3/6] вход: получен access + refresh (значения не печатаются)")

	profile, err := client.Get(base, "/api/test/user", accessToken)
	if err != nil {
		return err
	}
	if err := expect(profile, "GET /api/test/user", 200); err != nil {
		return err
	}
	fmt.Printf("[4/6] защищённый запрос: %s\n", oneLine(profile.Body))

	rotated, rotatedTokens, err := client.PostJSON(base, "/api/auth/refresh", map[string]any{
		"refreshToken": refreshToken,
	}, "")
	if err != nil {
		return err
	}
	if err := expect(rotated, "POST /api/auth/refresh", 200); err != nil {
		return err
	}

	reused, reusedBody, err := client.PostJSON(base, "/api/auth/refresh", map[string]any{
		"refreshToken": refreshToken,
	}, "")
	if err != nil {
		return err
	}
	if err := expect(reused, "POST /api/auth/refresh (повтор старого refresh)", 401); err != nil {
		return err
	}
	errorCode, _ := reusedBody["error"].(string)
	fmt.Printf("[5/6] refresh: старый токен отозван (повтор → %s)\n", errorCode)

	nextAccess, _ := rotatedTokens["accessToken"].(string)
	nextRefresh, _ := rotatedTokens["refreshToken"].(string)
	logout, _, err := client.PostJSON(base, "/api/auth/logout", map[string]any{
		"refreshToken": nextRefresh,
	}, nextAccess)
	if err != nil {
		return err
	}
	if err := expect(logout, "POST /api/auth/logout", 200); err != nil {
		return err
	}
	fmt.Println("[6/6] выход: refresh удалён")

	metrics, err := client.Get(base, "/metrics", "")
	if err != nil {
		return err
	}
	if err := expect(metrics, "GET /metrics", 200); err != nil {
		return err
	}
	fmt.Println("/metrics:")
	fmt.Println(oneLine(metrics.Body))
	fmt.Println("Демонстрация завершена: все шаги прошли успешно.")
	return nil
}

// oneLine убирает перевод строки из тела ответа для аккуратного вывода.
func oneLine(body string) string {
	return strings.TrimSpace(body)
}

func expect(resp cicd.Response, step string, want int) error {
	if resp.Status != want {
		return fmt.Errorf("%s: expected HTTP %d, received %d: %s", step, want, resp.Status, resp.Body)
	}
	return nil
}

func randomHex(bytesCount int) string {
	buf := make([]byte, bytesCount)
	if _, err := rand.Read(buf); err != nil {
		panic(err)
	}
	return hex.EncodeToString(buf)
}
