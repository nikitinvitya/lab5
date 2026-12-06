# Соответствие заданию

Проверка: лабораторная №5, JWT-аутентификация + тестирование + CI/CD.

## Сборка проекта

| Требование | Реализация |
|---|---|
| Приложение с JWT-аутентификацией из предыдущей работы | `cmd/server`, `internal/token`, `internal/service`, `internal/middleware` — код `lab4` перенесён в `lab5` без изменения поведения |
| База данных для хранения данных | PostgreSQL: локально и в тестах — `compose.yaml`/`staging.compose.yaml`, в облаке — `render.yaml` (инстанс `lab5-jwt-postgres`, логические базы `lab5_prod` и `lab5_staging`) |
| Сборка проекта | `Dockerfile` со стадиями `base` → `test` → `production`; CI собирает оба образа перед тестами |

## Тестирование

| Требование | Реализация |
|---|---|
| Юнит-тесты компонентов | `internal/token`, `internal/service`, `internal/middleware`, `internal/handler`, `internal/monitoring`, `internal/config` — проверка JWT, bcrypt, ролями, кодами ошибок, метриками и конфигурацией |
| Юнит-тесты инфраструктуры выката | `internal/cicd/deploy_test.go`, `internal/cicd/check_http_test.go`, `cmd/deploy/main_test.go` — логика Deploy Hook, отката и smoke-проверок |
| Интеграционные тесты взаимодействия компонентов | `tests/integration/staging_test.go` — регистрация, вход, защищённый маршрут, ротация refresh, выход, смена пароля, `/health` и `/metrics` на реальном окружении |
| Все тесты проходят | `go test ./...` — см. [VALIDATION.md](VALIDATION.md) |

## CI/CD

| Требование | Реализация |
|---|---|
| Бесплатный сервис CI/CD | GitHub Actions, `.github/workflows/ci-cd.yml` |
| Проект и интеграция с репозиторием | Workflow запускается на `push`, `pull_request` и вручную (`workflow_dispatch`) |
| Шаги тестирования при каждой сборке | Задание **Build and unit tests**: `go vet`, `go build`, `gofmt`, юнит-тесты Go |
| Автоматическое развёртывание после тестов | Задания **Deploy to public staging** → **Integration tests against staging** → **Deploy and verify production**, хуки Render |
| Развёрнутое приложение работает | Smoke-проверки `/health`, `X-App-Revision`, защищённого маршрута и `/metrics` в `internal/cicd/check_http.go` |

## Что нужно продемонстрировать

| Демонстрация | Как показать |
|---|---|
| Изменения в коде, коммит и push | `git add … && git commit && git push` → SHA виден в запуске Actions |
| Автоматическая сборка | Запуск создан событием `push`, задание **Build and unit tests** |
| Автоматические юнит-тесты | Логи `Run unit tests` и `Run deploy script unit tests` |
| Деплой на тестовое окружение | Задание **Deploy to public staging**, затем `curl $STAGING_URL/health` с нужным SHA, база и конфигурация из `render.yaml` |
| Дополнительное тестирование | Задание **Integration tests against staging**: JWT-сценарий на тестовом домене + регрессия |
| Деплой в продакшн | Задание **Deploy and verify production** после всех тестов |
| Система мониторинга | `GET /metrics`, вкладка Metrics в Render, шаг **Capture staging metrics** в CI |
| Откат при проблемах | Actions → **Run workflow** → `rollback_sha` → задание **Roll back production**, сверка `X-App-Revision` |
