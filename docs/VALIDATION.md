# Проверка лабораторной №5

Проверено 6 декабря 2026 года, macOS, Go 1.26.4, Docker 29.8.1.
Проект полностью на Go: Python и сторонние зависимости для инструментов
конвейера не используются.

## Результаты

```text
go vet ./...                       # без замечаний
gofmt -l .                         # пусто
go build ./...                      # cmd/server, cmd/deploy, cmd/initenv, cmd/demo

go test ./...                       # юнит-тесты
ok  cmd/deploy
ok  internal/cicd
ok  internal/config
ok  internal/handler
ok  internal/middleware
ok  internal/monitoring
ok  internal/service
ok  internal/token

go test -race ./internal/...       # без гонок в счётчиках метрик
ok

go test -v ./... | grep -c '--- PASS'    # 96 (111 с подтестами)
go test -v ./... | grep -c '--- SKIP'    # 3 интеграционных без STAGING_URL

STAGING_URL=http://localhost:8080 APP_REVISION=local go test -v ./tests/integration/...
--- PASS: TestReleaseIsDeployed
--- PASS: TestJWTAccountLifecycle
--- PASS: TestPublicRoutesAreReachable
PASS

docker build --target production -t lab5-auth:ci .
docker build --target test -t lab5-auth:tests .
docker run --rm lab5-auth:tests go vet ./...
docker run --rm lab5-auth:tests go build ./...
docker run --rm lab5-auth:tests          # те же 96 тестов внутри образа
```

Итого: **96 юнит-тестов Go** (111 с подтестами) и **3 интеграционных теста**
на живом окружении.

## Что проверялось

**JWT и сервис**
- Access-токен: поля `user_id`, `username`, `roles`, `type=access`, `sub`,
  срок `exp - iat` равен 15 минутам.
- Отклоняются просроченный токен, чужой секрет, другой алгоритм (HS384),
  refresh-токен вместо access, мусор вместо JWT.
- Refresh: 64 hex-символа, уникальность, хранение в БД только SHA-256-хеша,
  ротация при обновлении, отзыв после выхода и после смены пароля.
- Пароли: bcrypt-хеш вместо открытого текста, неверный пароль и неизвестный
  пользователь дают одинаковый `INVALID_CREDENTIALS`.
- Роли: `user` по умолчанию, запрет несуществующей роли, `403 FORBIDDEN` для
  админского маршрута без роли `admin`.

**HTTP-слой и middleware**
- `NO_TOKEN`, `TOKEN_INVALID`, `TOKEN_EXPIRED` различаются, работает и
  `x-access-token`.
- Коды ответов и формат ошибок для signup/signin/refresh/logout,
  change-password только с access-токеном.
- `/health` возвращает 200/503 по состоянию базы и отдаёт `X-App-Revision`.

**Мониторинг**
- Группировка кодов `2xx/3xx/4xx/5xx`, не-учёт scrape `/metrics`,
  gauge активных запросов, `auth_build_info`, текстовый формат Prometheus.

**Логика выката (`internal/cicd`, `cmd/deploy`)**
- POST на Deploy Hook содержит ровно `key` и `ref=<SHA>`; ссылки вне
  `api.render.com/deploy/srv-*` отклоняются без сетевого вызова.
- Не-2xx ответ Deploy Hook и сетевые ошибки валят выкат.
- `Promote`: успех — один вызов; неудача — повторный вызов с прошлой
  ревизией и сохранение исходной ошибки; без прошлой ревизии отката нет.
- `DeployStaging` не принимает production-адрес или production-хук.
- `WaitForRevision` проходит при совпадении ревизии и падает по таймауту.
- `httpsOrigin` и `ValidSHA` отвергают http, порты, пути, параметры,
  uppercase и короткие SHA.
- Переменные окружения staging/production: команда требует полного набора
  и не выкатывает staging с `ROLLBACK_SHA`.

**Интеграционно на живом стеке**
- `/health` с `X-App-Revision`, закрытие `/api/test/user` без токена,
  наличие метрик, полный JWT-сценарий (регистрация → вход → профиль →
  запрет админа → refresh → повтор старого refresh → выход → смена пароля →
  вход новым паролем) и публичные маршруты.

## Дополнительная проверка файлов

- Python в проекте отсутствует: ни одного `.py`, pytest и conftest не нужны.
- `go vet` и `go build ./...` проходят офлайн (`GOPROXY=off`) — командам
  выката не нужны скачиваемые модули.
- `docker compose config` и `docker compose -f staging.compose.yaml config`
  валидны; у `staging.compose.yaml` без `JWT_SECRET` ожидаемо падает
  интерполяция с подсказкой.
- `render.yaml` и `.github/workflows/ci-cd.yml` читаются как корректный YAML.
- Секретов в репозитории нет: `.env` в `.gitignore` и `.dockerignore`,
  в `render.yaml` только имена ресурсов, `cmd/initenv` не печатает секрет.

## Границы проверки

- Реальные сервисы Render, Deploy Hooks и переменные GitHub Actions здесь не
  создавались: настройка выполняется по [LAB5.md](LAB5.md) на своих аккаунтах.
- Публичные HTTPS-домены, деплой и откат в облаке не выполнялись — локально
  проверена логика (`internal/cicd`) и все smoke-проверки, которые она вызывает.
- Docker-образ собран и запущен локально: `compose.yaml` поднимает приложение
  с PostgreSQL, `cmd/demo` и интеграционные тесты прошли против него.

## Повторение проверки

```bash
go vet ./... && gofmt -l . && go build ./...
go test -count=1 ./...

docker build --target production -t lab5-auth:ci .
docker build --target test -t lab5-auth:tests .
docker run --rm lab5-auth:tests

go run ./cmd/initenv
docker compose up -d --build --wait
go run ./cmd/demo --base-url http://localhost:8080
STAGING_URL=http://localhost:8080 APP_REVISION=local \
  go test -count=1 -v ./tests/integration/...
docker compose down
```
