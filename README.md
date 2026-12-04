# lab5 — JWT-аутентификация, тестирование и CI/CD

Лабораторная №5 (N.5): приложение с JWT-аутентификацией из `lab4`, дополненное
юнит- и интеграционными тестами, контейнеризацией и конвейером CI/CD
(GitHub Actions → staging в Docker → production на Render), системой
мониторинга и процедурой отката.

Подробная инструкция по сдаче (загрузка на GitHub, подключение Render,
демонстрация CI/CD, мониторинга и отката): **[docs/LAB5.md](docs/LAB5.md)**.

## Что происходит после push

| Шаг в GitHub Actions | Что выполняется |
| --- | --- |
| Build production and test images | Docker собирает прод-образ приложения и отдельный образ для тестов (включая проверку `gofmt`). |
| Run unit tests | `go test ./...` внутри тестового образа: JWT, бизнес-логика аутентификации, роутер, метрики, логика деплоя и отката. |
| Deploy staging with PostgreSQL | Compose поднимает приложение и PostgreSQL 17; приложение проходит healthcheck на `/health`. |
| Run integration tests | Против живого staging прогоняется полный жизненный цикл JWT-сессии и контракт релиза (`/health` + `X-App-Revision`, Bearer-guard, `/metrics`). |
| Check staging metrics and resource usage | В лог попадают счётчики `/metrics` и вывод `docker stats` (CPU/RAM контейнеров). |
| Deploy and verify production | Для `main` после зелёного CI `cmd/deploy` передаёт Render SHA проверенного коммита через deploy hook и проверяет его по HTTPS. |
| Roll back | Ручной запуск workflow с `rollback_sha` переразворачивает ранее проверенную версию. |

## Структура проекта

```
lab5/
├── cmd/
│   ├── server/                     # точка входа приложения
│   └── deploy/                     # CLI прод-выката и отката (go run ./cmd/deploy)
├── internal/
│   ├── app/                        # фабрика роутера (общая для бинарника и тестов)
│   ├── config/                     # конфигурация из окружения (+ APP_REVISION/RENDER_GIT_COMMIT)
│   ├── database/                   # подключение к PostgreSQL (pgx)
│   ├── deploy/                     # promote/rollback логика (юнит-тестируемая)
│   ├── handler/                    # HTTP-обработчики, включая /health
│   ├── httpcheck/                  # HTTP-контракт: health, Bearer-guard, metrics
│   ├── middleware/                 # проверка access-токена и ролей
│   ├── monitoring/                 # счётчики запросов и /metrics
│   ├── models/ repository/ service/ token/ httpx/
├── tests/integration/              # интеграционные тесты против живого staging
├── .github/workflows/ci-cd.yml     # CI/CD-конвейер
├── Dockerfile                      # стадии: build → test → production
├── compose.yaml                    # локальный запуск (app + PostgreSQL)
├── staging.compose.yaml            # staging для CI
├── render.yaml                     # Render Blueprint (production)
└── docs/LAB5.md                    # инструкция по сдаче
```

## Токены (наследие lab4)

- **Access-токен** — JWT `HS256`, 15 минут, секрет из `JWT_SECRET`,
  payload: `user_id`, `username`, `roles`, `type=access`.
- **Refresh-токен** — случайная строка (64 hex), 7 дней; в БД хранится
  **SHA-256 хеш**. Новый вход и смена пароля отзывают прежние токены.
- Пароли — **bcrypt**-хеш, в ответах не возвращаются.

## Тесты

```bash
go test ./...        # юнит-тесты; интеграционные скипаются без STAGING_URL
go vet ./...
```

- **Юнит** (`internal/*_test.go`): выпуск/проверка JWT (срок, чужой секрет),
  бизнес-логика аутентификации на in-memory репозитории, маршрутизация и
  коды ошибок, счётчики `/health` и `/metrics`, логика деплоя/отката.
- **Интеграционные** (`tests/integration/`): регистрация → вход → защищённые
  маршруты → ротация refresh → смена пароля → выход, плюс контракт релиза.
  Запуск против живого окружения:

```bash
STAGING_URL=http://127.0.0.1:8080 APP_REVISION=local go test -v ./tests/integration/...
```

## Docker и CI/CD локально

```bash
docker build --target production -t lab5-auth:ci .
docker build --target test -t lab5-auth:tests .
docker run --rm lab5-auth:tests                       # юнит-тесты в контейнере

export JWT_SECRET="$(openssl rand -hex 32)"
export APP_REVISION=local
docker compose -f staging.compose.yaml up -d --wait
STAGING_URL=http://127.0.0.1:8080 APP_REVISION=local \
  docker run --rm --network host -e STAGING_URL -e APP_REVISION lab5-auth:tests \
  go test -count=1 -v ./tests/integration/...
docker compose -f staging.compose.yaml down --volumes
```

Локальный запуск без CI: `docker compose up -d --build` (приложение на
`http://localhost:8080`).

## Мониторинг

- `GET /health` — готовность (ping БД) и заголовок `X-App-Revision`
  с SHA задеплоенного коммита.
- `GET /metrics` — счётчики Prometheus-формата:
  `auth_http_requests_total{status_group="2xx|3xx|4xx|5xx"}`,
  `auth_http_request_duration_seconds_total`, `auth_http_requests_in_progress`.
  По значению `5xx` видны серверные ошибки, `4xx` растёт на ожидаемых
  401/409; `docker stats` в CI показывает CPU/RAM staging-контейнеров.

## Production и откат

Production разворачивается на Render из `render.yaml` (Docker + бесплатный
PostgreSQL). Деплой выполняется deploy hook'ом с `ref=<SHA>`, после чего
`cmd/deploy` проверяет `/health` (сверка `X-App-Revision` с SHA), Bearer-guard
и `/metrics`. Если проверка не прошла, скрипт автоматически возвращает
предыдущую проверенную ревизию; ручной откат — запуск workflow с полем
`rollback_sha` (см. docs/LAB5.md).

## Примеры запросов

```bash
curl -X POST http://localhost:8080/api/auth/signup \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","email":"admin@example.com","password":"adminpass","roles":["admin"]}'

curl -X POST http://localhost:8080/api/auth/signin \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"adminpass"}'

curl http://localhost:8080/api/test/admin -H "Authorization: Bearer <accessToken>"
curl http://localhost:8080/health
curl http://localhost:8080/metrics
```

| Метод | Маршрут | Доступ |
|---|---|---|
| `GET` | `/` | публичный |
| `GET` | `/health`, `/metrics` | публичный |
| `GET` | `/api/test/all` | публичный |
| `GET` | `/api/test/user` | access-токен |
| `GET` | `/api/test/admin` | access-токен + роль `admin` |
| `POST` | `/api/auth/signup`, `/signin`, `/refresh`, `/logout` | публичный |
| `POST` | `/api/auth/change-password` | access-токен |

## Проверка удалённого сервера (production)

Вместо `https://lab5-jwt-api.onrender.com` подставь адрес своего сервиса
с Render (он же `PRODUCTION_URL`). Полный сценарий «пропинговать» сервак:

```bash
BASE=https://lab5-jwt-api.onrender.com

# 1. Готовность и ревизия: ждём 200, {"status":"ok"} и X-App-Revision с SHA
curl -i $BASE/health

# 2. Bearer-guard без токена: ждём 401 {"error":"NO_TOKEN"}
curl -i $BASE/api/test/user

# 3. Счётчики запросов: auth_http_requests_total, duration, in_progress
curl $BASE/metrics

# 4. Регистрация и вход
curl -X POST $BASE/api/auth/signup \
  -H 'Content-Type: application/json' \
  -d '{"username":"ping-user","email":"ping@example.com","password":"ping-pass-1"}'

TOKENS=$(curl -s -X POST $BASE/api/auth/signin \
  -H 'Content-Type: application/json' \
  -d '{"username":"ping-user","password":"ping-pass-1"}')
echo "$TOKENS"

# 5. Защищённый маршрут с access-токеном: ждём 200
curl -i $BASE/api/test/user -H "Authorization: Bearer $(echo "$TOKENS" | sed -E 's/.*"accessToken":"([^"]+)".*/\1/')"

# 6. Роль: обычный юзер на админ-маршрут — ждём 403 FORBIDDEN
curl -i $BASE/api/test/admin -H "Authorization: Bearer $(echo "$TOKENS" | sed -E 's/.*"accessToken":"([^"]+)".*/\1/')"
```

Одна команда «всё сразу» (статусы всех проверок по порядку):

```bash
BASE=https://lab5-jwt-api.onrender.com
for path in /health /api/test/user /metrics; do
  printf '%-18s -> %s\n' "$path" "$(curl -s -o /dev/null -w '%{http_code}' $BASE$path)"
done
```

Ожидаемые коды: `/health` → **200**, `/api/test/user` без токена → **401**,
`/metrics` → **200**.

Примечания:
- бесплатный Render просыпается ~30–60 секунд после простоя — первый запрос
  может вернуть 502/503, повтори его через минуту;
- `X-App-Revision` должен совпадать с SHA из лога шага
  *Deploy and verify production* — так проверяется, что задеплоен именно
  тестируемый коммит.
