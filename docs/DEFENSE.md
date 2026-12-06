# Защита лабораторной №5. JWT и CI/CD

**Порядок показа:** репозиторий → push → сборка и тесты → staging →
интеграционные тесты → production → мониторинг → откат.

## 1. Представить проект и архитектуру

**Что открыть.** Репозиторий, ветка `main`, файл
`.github/workflows/ci-cd.yml`, `render.yaml` и `Dockerfile`.

**Что сказать.** «Я взял приложение с JWT-аутентификацией из лабораторной №4:
Go, PostgreSQL, access-JWT на 15 минут и refresh с хранением SHA-256-хеша.
В lab5 добавил проверку готовности `/health` с заголовком ревизии, метрики
`/metrics`, юнит- и интеграционные тесты и конвейер GitHub Actions: сборка →
staging → интеграционные тесты → production. Развёртывание идёт на Render,
две раздельные базы PostgreSQL — для тестового окружения и продакшна».

**Если попросят показать настройки.** В Render сервисы `lab5-jwt-staging` и
`lab5-jwt-api`, база `lab5-jwt-postgres` с двумя логическими базами
`lab5_prod` (production) и `lab5_staging` (staging) — бесплатный тариф
Render допускает одну активную базу на workspace.
У обоих сервисов **Auto-Deploy → Off**, **Health Check Path** `/health`.
В GitHub → Settings → Secrets and variables → Actions лежат `STAGING_URL`,
`PRODUCTION_URL`, `RENDER_STAGING_DEPLOY_HOOK`, `RENDER_DEPLOY_HOOK`.
Покажите имена настроек, не раскрывая секретные значения.

## 2. Сделать коммит и показать автоматический запуск

```bash
git switch main
git pull --ff-only
git add README.md
git commit -m "Document the production revision check"
git push origin main
git rev-parse HEAD
```

**Что показать.** Скопированный SHA и самый свежий запуск **Lab 5 CI/CD**:
он создан событием `push`, относится к `main` и показывает тот же коммит.

**Что сказать.** «После push GitHub Actions автоматически запускает workflow
для нового коммита. SHA связывает изменения в Git, тестирование и выпущенную
версию — он же возвращается приложением в `X-App-Revision`».

## 3. Показать сборку и юнит-тесты

**Что открыть.** Задание **Build and unit tests**: шаги
**Build production and test images**, **Run static analysis**,
**Run unit tests**, **Run deploy script unit tests**.

**Что сказать.** «Docker собирает два образа: production с бинарником и test
с компилятором и исходниками. В test-образе запускаются `go vet`, проверка
`gofmt` и все юнит-тесты: JWT, bcrypt, роли, middleware, коды ошибок,
метрики и конфигурация. Отдельно тестируется логика выката — Deploy Hook,
откат и smoke-проверки развёрнутого окружения».

**Если спросят про интеграционные тесты.** Они не требуют базы: проверяют
HTTP-поведение и пропускаются, пока не задан `STAGING_URL`, поэтому в
юнит-этапе тихо пропускаются и запускаются на следующем шаге против staging.
Скриптов на Python в проекте нет: и приложение, и инструменты выката собраны
на Go, поэтому для CI нужен только Go и Docker.

## 4. Показать деплой на тестовое окружение

**Что открыть.** Задание **Deploy to public staging** и домен из
`STAGING_URL` в терминале:

```bash
curl -si "$STAGING_URL/health"
```

**Что сказать.** «После юнит-тестов workflow вызывает Deploy Hook staging —
Render выкатывает конкретный SHA. Пока деплой не отдаст нужную ревизию,
задание ждёт и проверяет smoke-тесты: `/health` отвечает 200, ревизия
совпадает с SHA коммита, защищённый маршрут закрыт без токена, метрики
доступны. Тестовая база и конфигурация — из `render.yaml`».

## 5. Показать интеграционные тесты

**Что открыть.** Задание **Integration tests against staging**, шаг
**Run integration tests against staging** (лог содержит `STAGING_URL` и SHA).

**Что сказать.** «Тесты выполняются уже на развёрнутом домене: регистрация,
вход, профиль по access-токену, запрет админского маршрута для роли `user`,
ротация refresh и отказ старого refresh, выход, смена пароля и вход новым
паролем. Затем идёт полная регрессия юнит-тестов и сбор метрик staging».

## 6. Показать деплой в продакшн

**Что открыть.** Задание **Deploy and verify production** и
`curl -si https://<production>/health`.

**Что сказать.** «Production выкатывается только после успешных
интеграционных тестов и берёт тот же SHA. Отдельный сервис и отдельная база
PostgreSQL, свой JWT_SECRET. Если smoke-проверка нового релиза не проходит,
скрипт автоматически запрашивает возврат на предыдущий проверенный SHA».

## 7. Показать мониторинг

```bash
curl "$STAGING_URL/metrics"
```

**Что сказать.** «Ключевые показатели: `auth_http_requests_total` по группам
кодов — в частности `5xx` для серверных ошибок, суммарное время обработки,
количество запросов в обработке, `auth_build_info` с ревизией и аптайм
процесса. Те же метрики пишутся в лог CI на шаге **Capture staging metrics**,
а во вкладке Metrics Render видны графики CPU и памяти для staging и
production отдельно».

## 8. Показать откат

**Что сделать.** Actions → **Lab 5 CI/CD** → **Run workflow** → ветка `main`
→ в поле `rollback_sha` передать полный SHA предыдущего рабочего релиза.

**Что показать.** Задание **Roll back production to a known-good revision** и
после него:

```bash
curl -si https://<production>/health | grep X-App-Revision
```

**Что сказать.** «Откат — это выкат уже проверенной версии по тому же
механизму: Deploy Hook с `ref=<SHA>` и повторные smoke-проверки. Данные
PostgreSQL не меняются, поэтому откат безопасен для пользователей».

## Полезные команды для вопросов

```bash
# все тесты локально
go test -count=1 ./...

# полный локальный стек с демонстрацией
go run ./cmd/initenv && docker compose up -d --build --wait
go run ./cmd/demo --base-url http://localhost:8080

# интеграционные тесты против локального стека
STAGING_URL=http://localhost:8080 APP_REVISION=local \
  go test -count=1 -v ./tests/integration/...
```
