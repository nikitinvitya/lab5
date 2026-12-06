# Лабораторная №5. JWT и CI/CD

Пайплайн: коммит → сборка и юнит-тесты → staging → интеграционные тесты →
production → мониторинг → откат при необходимости.

Ветка `main` — единственная, на которой публикуются staging и production.
Push в другие ветки и pull request выполняют только сборку и тесты: если
юнит-тесты не прошли, staging остаётся на предыдущей версии, а production
этап пропускается.

## Путь коммита из main

| Задание GitHub Actions | Что выполняется |
| --- | --- |
| Build and unit tests | Docker собирает образы `production` и `test`, запускает `go vet`, `go build`, `gofmt` и юнит-тесты Go, включая тесты логики выката. |
| Deploy to public staging | После юнит-тестов workflow вызывает Deploy Hook тестового сервиса. Через HTTPS проверяется `/health`, заголовок `X-App-Revision` с SHA нового коммита, закрытие `/api/test/user` и наличие `/metrics`. |
| Integration tests against staging | Go-тесты выполняют регистрацию, вход, защищённый запрос, запрет админского маршрута, ротацию refresh, выход и смену пароля прямо на тестовом домене. Затем запускается полная регрессия и сохраняются метрики staging. |
| Deploy and verify production | После успешной интеграции workflow выкатывает тот же SHA на production-сервис и проверяет его по HTTPS. |
| Roll back production | Ручной запуск с `rollback_sha`: production переводится на указанный SHA и проверяется повторно. |

Если падает развёртывание staging или интеграционные тесты, production-этап
пропускается. Если новый production-релиз не прошёл smoke-проверку,
`go run ./cmd/deploy` автоматически запрашивает возврат на предыдущий
проверенный SHA и повторяет проверку.

## 1. Создать проект в Render

1. Зарегистрируйтесь на [Render](https://dashboard.render.com/) (бесплатный тариф).
2. Откройте **New → Blueprint** и укажите репозиторий с этим проектом.
   Render прочитает `render.yaml` и создаст:
   - веб-сервис `lab5-jwt-staging` (тестовое окружение),
   - веб-сервис `lab5-jwt-api` (продакшн),
   - PostgreSQL-инстанс `lab5-jwt-postgres`.
3. Оба веб-сервиса должны использовать **Docker**, регион **Frankfurt**,
   тариф **Free** и **Health Check Path** `/health`.
4. В **Settings → Deploy** у обоих сервисов выключите **Auto-Deploy**:
   релиз запускает GitHub Actions после прохождения тестов.
5. У каждого сервиса создайте **Settings → Deploy → Deploy Hook** и скопируйте
   секретную ссылку: одна для staging, другая для production.

### Логические базы на одном инстансе

Бесплатный тариф Render разрешает **только одну активную PostgreSQL-базу на
workspace** ([документация](https://render.com/docs/free)), поэтому staging и
production живут на одном инстансе `lab5-jwt-postgres`, но в **разных
логических базах** — данные окружений не пересекаются.

Создайте обе базы один раз через **Connect → PSQL Command**:

```sql
CREATE DATABASE lab5_prod;
CREATE DATABASE lab5_staging;
```

`render.yaml` подключает сервисы к ним через дискретные свойства
`fromDatabase` (`host`, `port`, `user`, `password`) и подставляет имя базы
в `DATABASE_URL` интерполяцией — строка подключения с паролем в Git не
попадает.

Ключевые настройки каждого сервиса:

| Переменная | Назначение |
| --- | --- |
| `PGHOST`, `PGPORT`, `PGUSER`, `PGPASSWORD` | Реквизиты инстанса из `fromDatabase` |
| `PGDATABASE` | Имя логической базы: `lab5_staging` или `lab5_prod` |
| `DATABASE_URL` | Собирается из `PG*`-переменных; пароль остаётся в Render |
| `JWT_SECRET` | Отдельный случайный ключ на каждый сервис (**Generate**) |
| `PORT` | `8080` |
| `RENDER_GIT_COMMIT` | Подставляется Render автоматически; приложение возвращает его как `X-App-Revision` |

Секреты и строки подключения сами по себе в Git не попадают: `render.yaml`
хранит только имена ресурсов, а значения подставляет Render.

## 2. Подключить репозиторий к GitHub Actions

В репозитории откройте **Settings → Secrets and variables → Actions** и
сохраните параметры уровня репозитория.

| Вкладка | Имя | Значение |
| --- | --- | --- |
| Variables | `STAGING_URL` | Публичный HTTPS-адрес staging без пути |
| Variables | `PRODUCTION_URL` | Публичный HTTPS-адрес production без пути |
| Secrets | `RENDER_STAGING_DEPLOY_HOOK` | Deploy Hook staging-сервиса |
| Secrets | `RENDER_DEPLOY_HOOK` | Deploy Hook production-сервиса |

Workflow дополнительно проверяет, что адреса и Render-сервисы различаются:
staging и production не могут быть одним и тем же сервисом.

## 3. Демонстрация после push

```bash
git switch main
git pull --ff-only
git add README.md
git commit -m "Document the production revision check"
git push origin main
git rev-parse HEAD
```

Откройте **Actions → Lab 5 CI/CD** и покажите задания в порядке выполнения.
Сам свежий запуск создаётся событием `push` и показывает тот же SHA, что и
`git rev-parse HEAD`. На шаге **Test the deployed JWT API over HTTPS** видны
домен и SHA.

Ручная проверка обоих адресов:

```bash
export STAGING_URL=https://<имя-стaging>.onrender.com
curl -i "$STAGING_URL/health"
curl -i https://<имя-production>.onrender.com/health
curl "$STAGING_URL/metrics"
```

Оба `/health` возвращают `200` и поле `status` со значением `ok`, а заголовки
`X-App-Revision` совпадают с SHA коммита. После отката production может
обслуживать другой SHA.

## 4. Мониторинг

Ключевые показатели собраны в трёх местах:

1. **`GET /metrics`** — счётчики приложения:

   ```text
   auth_http_requests_total{status_group="5xx"} 0
   auth_http_request_duration_seconds_total 0.527861
   auth_http_requests_in_progress 0
   auth_build_info{revision="e715a9c..."} 1
   auth_process_uptime_seconds 39
   ```

   `5xx` — серверные ошибки с момента старта процесса; `auth_build_info`
   показывает, какая именно версия сейчас работает.

2. **Вкладка Metrics в Render** — графики CPU, памяти и задержек для staging
   и production отдельно.

3. **Шаг Capture staging metrics в CI** — метрики сохраняются в лог запуска
   после интеграционных тестов, поэтому их видно в каждом прогоне.

На что смотреть в первую очередь: рост `5xx`, постоянно растущий
`auth_process_uptime_seconds` без роста запросов (утечки), высокий
`auth_http_requests_in_progress` и доступность обоих `/health`.

## 5. Откат production

1. Откройте **Actions → Lab 5 CI/CD → Run workflow**, выберите `main`.
2. В поле `rollback_sha` передайте полный 40-символьный SHA предыдущей
   рабочей версии (например, `git log --format=%H -1` нужного коммита).
3. После зелёного задания **Roll back production to a known-good revision**
   проверьте ревизию:

   ```bash
   curl -si https://<имя-production>.onrender.com/health | grep X-App-Revision
   ```

Если новый релиз не прошёл smoke-проверку, workflow сам пытается вернуть
предыдущий доступный SHA. Откат приложения не меняет данные PostgreSQL.

## 6. Локальная проверка перед публикацией

```bash
# юнит-тесты и статический анализ, как в CI
docker build --target production -t lab5-auth:ci .
docker build --target test -t lab5-auth:tests .
docker run --rm lab5-auth:tests go vet ./...
docker run --rm lab5-auth:tests

# полный локальный стек
go run ./cmd/initenv
docker compose up -d --build --wait
go run ./cmd/demo --base-url http://localhost:8080

# интеграционные тесты против локального стека
STAGING_URL=http://localhost:8080 APP_REVISION=local \
  go test -count=1 -v ./tests/integration/...
```

Ручной локальный staging с отдельной базой:

```bash
docker build --target production -t lab5-auth:ci .
export JWT_SECRET="$(openssl rand -hex 32)"
export APP_REVISION=local
docker compose -f staging.compose.yaml up -d --wait
STAGING_URL=http://localhost:8080 APP_REVISION=local \
  go test -count=1 -v ./tests/integration/...
docker compose -f staging.compose.yaml down -v
```

## 7. Бесплатный тариф и подводные камни

- Бесплатные веб-сервисы Render засыпают после простоя и делят лимит часов
  рабочего пространства.
- Бесплатный Render PostgreSQL действует 30 дней с момента создания:
  перед защитой проверьте доступность обоих доменов.
- У каждого окружения своя база и свой `JWT_SECRET`: токен staging не
  работает в production и наоборот.
- Ветки, отличные от `main`, и pull request публикации не выполняют.
