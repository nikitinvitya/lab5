# lab5 — JWT-аутентификация и CI/CD

Продолжение `lab4`: то же Go-приложение с JWT-аутентификацией и PostgreSQL,
дополненное проверкой готовности, метриками, тестами и конвейером CI/CD.

Пайплайн построен по образцу `fastapi-auth-task5`: GitHub Actions собирает
образы, гоняет тесты, выкатывает ревизию в staging, прогоняет интеграционные
тесты на тестовом домене и только после этого публикует production. Откат —
отдельным запуском workflow.

## Что добавлено по сравнению с lab4

| Возможность | Где реализовано |
|---|---|
| `GET /health` — готовность приложения и базы | `internal/handler/health_handler.go` |
| `GET /metrics` — метрики в формате Prometheus | `internal/monitoring/metrics.go` |
| `X-App-Revision` — SHA развёрнутого коммита | `internal/config`, `/health` |
| Юнит-тесты (Go) | `*_test.go` рядом с пакетами |
| Интеграционные тесты на живом окружении | `tests/integration/` |
| Юнит-тесты логики выката и проверок | `internal/cicd` |
| Сборка в Docker (production/test) | `Dockerfile` |
| Локальный стек и тестовый профиль | `compose.yaml`, `staging.compose.yaml` |
| Инфраструктура Render (staging + production) | `render.yaml` |
| Конвейер CI/CD с откатом | `.github/workflows/ci-cd.yml` |

## Структура проекта

```
lab5/
├── .github/workflows/ci-cd.yml    # сборка, тесты, staging, production, откат
├── cmd/
│   ├── server/                    # точка входа приложения
│   ├── deploy/                    # выкат в staging/production (его зовёт CI)
│   ├── initenv/                   # создание .env со случайным секретом
│   └── demo/                      # сценарий демонстрации
├── internal/
│   ├── config/                    # настройки окружения + ревизия
│   ├── database/                  # подключение к PostgreSQL
│   ├── models/                    # модели и DTO
│   ├── token/                     # выпуск/проверка JWT
│   ├── repository/                # доступ к данным + миграции
│   ├── service/                   # бизнес-логика аутентификации
│   ├── middleware/                # проверка токена и роли
│   ├── httpx/                     # единый формат ответов
│   ├── handler/                   # HTTP-обработчики, health
│   ├── monitoring/                # счётчики и /metrics
│   └── cicd/                      # HTTP-проверки и логика выката (с тестами)
├── tests/integration/             # Go: проверки против staging
├── docs/                          # LAB5, REQUIREMENTS, VALIDATION, DEFENSE
├── Dockerfile                     # base → test → production
├── compose.yaml                   # локальный запуск
├── staging.compose.yaml           # локальная проверка staging
├── render.yaml                    # сервисы и базы Render
└── README.md
```

## Быстрый старт

Нужен Docker Compose v2.

```bash
go run ./cmd/initenv                 # создаёт .env со случайным JWT-секретом
docker compose up -d --build --wait
docker compose ps
```

| Адрес | Назначение |
|---|---|
| http://localhost:8080 | API |
| http://localhost:8080/health | Готовность и `X-App-Revision` |
| http://localhost:8080/metrics | Метрики Prometheus |

Сценарий демонстрации (регистрация → вход → защищённый запрос → refresh → выход):

```bash
go run ./cmd/demo --base-url http://localhost:8080
```

Остановка:

```bash
docker compose down
```

## Тесты

```bash
# юнит-тесты Go, включая логику выката
# (интеграционные пропускаются без STAGING_URL)
go test ./...

# те же тесты внутри Docker, как в CI
docker build --target test -t lab5-auth:tests .
docker run --rm lab5-auth:tests
docker run --rm lab5-auth:tests go vet ./...
docker run --rm lab5-auth:tests go build ./...

# интеграционные тесты против работающего окружения
STAGING_URL=http://localhost:8080 APP_REVISION=local \
  go test -count=1 -v ./tests/integration/...
```

## CI/CD

Workflow `.github/workflows/ci-cd.yml` выполняет пять заданий:

| Задание | Что делает |
|---|---|
| Build and unit tests | Сборка Docker-образов, `go vet`, `go build`, `gofmt` и юнит-тесты Go |
| Deploy to public staging | Выкат SHA в staging через Deploy Hook и ожидание ревизии |
| Integration tests against staging | Тесты JWT-сценария на тестовом домене, регрессия, метрики |
| Deploy and verify production | Выкат того же SHA в production после всех тестов |
| Roll back production | Ручной откат на выбранный SHA (`workflow_dispatch`) |

Подробная инструкция по настройке Render и GitHub — [docs/LAB5.md](docs/LAB5.md).

## Мониторинг

`GET /metrics` отдаёт:

- `auth_http_requests_total{status_group="2xx"|"3xx"|"4xx"|"5xx"}` — количество
  ответов по группам, включая серверные ошибки;
- `auth_http_request_duration_seconds_total` — суммарное время обработки;
- `auth_http_requests_in_progress` — запросы, которые обрабатываются прямо сейчас;
- `auth_build_info{revision="..."}` — SHA развёрнутой версии;
- `auth_process_uptime_seconds` — время работы процесса.

CI дополнительно сохраняет метрики staging после интеграционных тестов, а в
Render вкладка **Metrics** показывает нагрузку на CPU и память.

## Откат

Actions → **Lab 5 CI/CD** → **Run workflow** → ветка `main` → в поле
`rollback_sha` передать полный SHA проверенной версии. После зелёного задания
**Roll back production** на production обслуживается этот SHA (сверяется по
заголовку `X-App-Revision` в `/health`). Данные PostgreSQL при откате не меняются.

## API

| Метод | Маршрут | Доступ | Описание |
|---|---|---|---|
| `GET` | `/` | публичный | `lab 5` |
| `GET` | `/health` | публичный | готовность и ревизия |
| `GET` | `/metrics` | публичный | метрики Prometheus |
| `GET` | `/api/test/all` | публичный | `Test info lab5.` |
| `GET` | `/api/test/user` | access-токен | `Test User lab5.` |
| `GET` | `/api/test/admin` | access-токен + роль `admin` | `Test Admin lab5.` |
| `POST` | `/api/auth/signup` | публичный | регистрация |
| `POST` | `/api/auth/signin` | публичный | вход, пара токенов |
| `POST` | `/api/auth/refresh` | публичный | обновление пары |
| `POST` | `/api/auth/logout` | публичный | выход |
| `POST` | `/api/auth/change-password` | access-токен | смена пароля |

Токен передаётся в `Authorization: Bearer <accessToken>` либо `x-access-token`.

## Примеры запросов

```bash
curl -i http://localhost:8080/api/auth/signup \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","email":"admin@example.com","password":"adminpass","roles":["admin"]}'

curl -s http://localhost:8080/api/auth/signin \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"adminpass"}'

curl -i http://localhost:8080/api/test/user \
  -H "Authorization: Bearer <accessToken>"

curl -i http://localhost:8080/api/auth/refresh \
  -H 'Content-Type: application/json' \
  -d '{"refreshToken":"<refreshToken>"}'
```

## Документация

- [docs/LAB5.md](docs/LAB5.md) — настройка CI/CD, деплой, мониторинг, откат
- [docs/REQUIREMENTS.md](docs/REQUIREMENTS.md) — соответствие заданию
- [docs/VALIDATION.md](docs/VALIDATION.md) — что проверено и как повторить
- [docs/DEFENSE.md](docs/DEFENSE.md) — порядок демонстрации на защите

```

BASE="https://lab5-jwt-api.onrender.com"   # для стейджа: https://lab5-jwt-staging-slbo.onrender.com

# ── 1. РЕГИСТРАЦИЯ ──────────────────────────────────────────────
curl -si -X POST "$BASE/api/auth/signup" \
  -H "Content-Type: application/json" \
  -d '{"username":"server_check","email":"server_check@example.com","password":"Passw0rd!"}'
# ожидаем: HTTP/1.1 201 Created и {"message":"User registered successfully!"}

# ── 2. ВХОД ─────────────────────────────────────────────────────
LOGIN=$(curl -s -X POST "$BASE/api/auth/signin" \
  -H "Content-Type: application/json" \
  -d '{"username":"server_check","password":"Passw0rd!"}')
echo "$LOGIN"
# ожидаем: {"id":...,"username":"server_check","accessToken":"eyJ...","refreshToken":"..."}

ACCESS=$(echo "$LOGIN" | python3 -c 'import sys,json;print(json.load(sys.stdin)["accessToken"])')
REFRESH=$(echo "$LOGIN" | python3 -c 'import sys,json;print(json.load(sys.stdin)["refreshToken"])')
echo "ACCESS=${ACCESS:0:40}..."

# неверный пароль
curl -s -X POST "$BASE/api/auth/signin" \
  -H "Content-Type: application/json" \
  -d '{"username":"server_check","password":"wrong"}'
# ожидаем: 401 {"error":"INVALID_CREDENTIALS",...}

# ── 3. ДОСТУП ЗАЩИЩЁННОГО ЭНДПОИНТА ─────────────────────────────
curl -si "$BASE/api/test/user" -H "Authorization: Bearer $ACCESS"
# ожидаем: 200 {"message":"Test User lab5.","username":"server_check"}

curl -s "$BASE/api/test/user"                    # без токена → 401 NO_TOKEN
curl -s "$BASE/api/test/user" -H "Authorization: Bearer bad.token"  # → 401 TOKEN_INVALID

# ── 4. ОБНОВЛЕНИЕ ТОКЕНА ────────────────────────────────────────
REFRESH_RESP=$(curl -s -X POST "$BASE/api/auth/refresh" \
  -H "Content-Type: application/json" \
  -d "{\"refreshToken\":\"$REFRESH\"}")
echo "$REFRESH_RESP"
ACCESS=$(echo "$REFRESH_RESP" | python3 -c 'import sys,json;print(json.load(sys.stdin)["accessToken"])')
REFRESH=$(echo "$REFRESH_RESP" | python3 -c 'import sys,json;print(json.load(sys.stdin)["refreshToken"])')

# повторное использование старого refresh → должен быть отклонён (ротация)
curl -s -X POST "$BASE/api/auth/refresh" \
  -H "Content-Type: application/json" \
  -d "{\"refreshToken\":\"$REFRESH\"}"   # подставь СТАРЫЙ токен → 401 INVALID_REFRESH_TOKEN

# ── 5. ВЫХОД (logout инвалидирует refresh) ──────────────────────
curl -si -X POST "$BASE/api/auth/logout" \
  -H "Content-Type: application/json" \
  -d "{\"refreshToken\":\"$REFRESH\"}"
# ожидаем: 200 {"message":"Logged out successfully!"}

curl -s -X POST "$BASE/api/auth/refresh" \
  -H "Content-Type: application/json" \
  -d "{\"refreshToken\":\"$REFRESH\"}"
# ожидаем: 401 {"error":"INVALID_REFRESH_TOKEN",...} — токен уже отозван

curl -s "$BASE/health"; echo
curl -s "$BASE/metrics" | grep -E 'status_group|uptime'
```