// Команда создаёт .env из .env.example (или дополняет существующий)
// криптографически случайным JWT-секретом, не трогая остальные настройки.
//
// go run ./cmd/initenv
package main

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	secretLine   = regexp.MustCompile(`(?m)^JWT_SECRET=(.*)$`)
	placeholders = map[string]struct{}{
		"":                              {},
		"test-lab5-secret-key":          {},
		"replace-with-generated-secret": {},
	}
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	root, err := projectRoot()
	if err != nil {
		return err
	}

	envPath := filepath.Join(root, ".env")
	text, err := os.ReadFile(envPath)
	switch {
	case err == nil:
		// работаем с существующим файлом
	case errors.Is(err, os.ErrNotExist):
		example, err := os.ReadFile(filepath.Join(root, ".env.example"))
		if err != nil {
			return fmt.Errorf("cannot read .env.example: %w", err)
		}
		text = example
	default:
		return fmt.Errorf("cannot read .env: %w", err)
	}

	content := string(text)
	match := secretLine.FindStringSubmatchIndex(content)

	switch {
	case match == nil:
		content = strings.TrimRight(content, "\n") + "\nJWT_SECRET=" + randomSecret() + "\n"
	case isPlaceholder(strings.Trim(content[match[2]:match[3]], " '\"")):
		content = content[:match[0]] + "JWT_SECRET=" + randomSecret() + content[match[1]:]
	default:
		fmt.Println("Existing JWT_SECRET preserved.")
	}

	if err := os.WriteFile(envPath, []byte(content), 0o600); err != nil {
		return fmt.Errorf("cannot write .env: %w", err)
	}
	fmt.Println(".env ready. The secret was not printed. Keep this file private.")
	return nil
}

func isPlaceholder(value string) bool {
	_, ok := placeholders[value]
	return ok
}

// randomSecret возвращает 48 байт криптографической случайности в base64url.
func randomSecret() string {
	buf := make([]byte, 48)
	if _, err := rand.Read(buf); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(buf)
}

// projectRoot ищет каталог с go.mod, начиная с текущего.
func projectRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("go.mod not found: run the command inside the project")
		}
		dir = parent
	}
}
