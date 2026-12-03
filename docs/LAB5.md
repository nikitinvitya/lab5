# Лабораторная №5. JWT, тестирование и CI/CD

Go-приложение из лабораторной №4 хранит пользователей в PostgreSQL: локально и
в staging — в контейнере Compose, в production — в бесплатной базе Render.
Конвейер GitHub Actions собирает образы, гоняет юнит-тесты, поднимает staging,
против него идут интеграционные тесты, а после зелёного CI проверенный SHA
уезжает в production и подтверждается по HTTPS.

## Что происходит после push

| Шаг в GitHub Actions | Что выполняется |
| --- | --- |
| Build production and test images | Docker собирает прод-образ и тестовый образ; сборка падает, если `gofmt` нашёл неотформатированный код. |
| Run unit tests | `go test ./...` внутри тестового контейнера: JWT, сервис аутентификации, роутер и коды ошибок, `/health` и `/metrics`, логика деплоя и отката. |
| Deploy staging with PostgreSQL | `staging.compose.yaml` запускает приложение и PostgreSQL 17; readiness проверяется на `/health`. |
| Run integration tests | Контейнер с тестами (host-сеть) прогоняет жизненный цикл JWT-сессии против живого staging и контракт релиза: сверку `X-App-Revision` с SHA, Bearer-guard и `/metrics`. |
| Check staging metrics and resource usage | В лог попадают счётчики `/metrics` и `docker stats` с CPU/RAM контейнеров. |
| Deploy and verify production | Для `main` после зелёного CI `cmd/deploy` передаёт Render SHA коммита через deploy hook и проверяет его по HTTPS. |
| Roll back | Ручной запуск workflow с `rollback_sha` переразворачивает ранее проверенную версию. |

Staging создаётся на время одного запуска и удаляется вместе с томами. Для
pull request выполняется CI со staging, без прод-этапа.

## 1. Загрузка на GitHub

Создайте пустой репозиторий (без README, лицензии и шаблона .gitignore) и
запушьте проект:

```bash
cd lab5
git remote add origin https://github.com/ВАШ_ЛОГИН/lab5-jwt-cicd.git
git push -u origin main
```

Частный репозиторий использует включённые в тариф минуты GitHub Actions; для
публичного репозитория стандартные раннеры бесплатны. На вкладке **Actions**
откройте запуск **Lab 5 CI/CD** и дождитесь завершения блока `ci` (Build →
unit tests → staging → integration tests → metrics).

## 2. Подключение Render

1. В [Render Dashboard](https://dashboard.render.com/) через GitHub выберите
   **New → Blueprint**, подключите репозиторий и ветку `main`. Если репозитория
   нет в списке, дайте Render доступ к нему в настройках GitHub App.
2. Убедитесь, что Blueprint нашёл `render.yaml`, и подтвердите два ресурса с
   тарифом **Free**: `lab5-jwt-api` и `lab5-jwt-postgres`. Blueprint свяжет
   сервис с базой и сгенерирует `JWT_SECRET`.
3. Дождитесь первого **Live** и проверьте:
   `curl https://ВАШ-СЕРВИС.onrender.com/health` → `{"status":"ok"}` и заголовок
   `X-App-Revision`.
4. В **Settings** сервиса отключите **Auto-Deploy** и скопируйте **Deploy Hook**.
5. В GitHub: **Settings → Secrets and variables → Actions** создайте secret
   `RENDER_DEPLOY_HOOK` (Deploy Hook) и переменную `PRODUCTION_URL` со значением
   HTTPS-адреса сервиса без пути, например `https://lab5-jwt-api.onrender.com`.
   Переменная включает прод-этап workflow.

Бесплатный Web Service засыпает после простоя, а бесплатный PostgreSQL Render
действует 30 дней — проверьте, что срок базы покрывает дату сдачи.

## 3. Демонстрация CI/CD и мониторинга

1. Сделайте небольшой коммит (например, добавьте в README ссылку на учебный
   сервис): `git add README.md && git commit -m "Document lab deployment" && git push`.
2. На вкладке **Actions** откройте новый запуск и разверните логи: сборку,
   юнит-тесты, запуск PostgreSQL, интеграционные тесты и блок
   **Deploy and verify production**.
3. Сравните Git SHA в логе выпуска с заголовком живого сервиса:

   ```bash
   curl -i https://ВАШ-СЕРВИС.onrender.com/health
   curl -i https://ВАШ-СЕРВИС.onrender.com/api/test/user    # ожидается 401 NO_TOKEN
   curl https://ВАШ-СЕРВИС.onrender.com/metrics
   ```

   Ожидается **200** с `{"status":"ok"}`, `X-App-Revision` равный SHA коммита,
   **401** без токена и счётчики запросов. Попробуйте полный сценарий вручную:

   ```bash
   curl -X POST https://ВАШ-СЕРВИС.onrender.com/api/auth/signup \
     -H 'Content-Type: application/json' \
     -d '{"username":"demo","email":"demo@example.com","password":"demo-pass-1"}'
   curl -X POST https://ВАШ-СЕРВИС.onrender.com/api/auth/signin \
     -H 'Content-Type: application/json' \
     -d '{"username":"demo","password":"demo-pass-1"}'
   curl https://ВАШ-СЕРВИС.onrender.com/api/test/user \
     -H "Authorization: Bearer <accessToken>"
   ```

4. **Мониторинг**: в логе шага *Check staging metrics and resource usage*
   покажите счётчики и CPU/RAM контейнеров (`docker stats`), на Render откройте
   **Metrics → Application Metrics** и покажите загрузку CPU/памяти во время
   демонстрации. На `/metrics` значение
   `auth_http_requests_total{status_group="5xx"}` — серверные ошибки,
   `4xx` растёт на ожидаемых 401/409. Счётчики процесса обнуляются при его
   перезапуске.

## 4. Проверка отката

1. Возьмите SHA первого зелёного прод-выпуска из лога *Deploy and verify
   production*.
2. В GitHub: **Actions → Lab 5 CI/CD → Run workflow**, выберите `main`,
   введите SHA в поле `rollback_sha` и запустите. Запустится job `rollback`:
   deploy hook переразворачивает эту ревизию, скрипт проверяет её по HTTPS.
3. Снова сравните `X-App-Revision` с введённым SHA.

Если проверка нового выпуска не проходит по таймауту, deploy-скрипт сам
возвращает предыдущую проверенную ревизию, но запуск остаётся красным, чтобы
сбой был виден в истории. Откат относится к коду и образу — PostgreSQL
сохраняется. Первый выпуск предыдущей версии не имеет.

## 5. Локальный прогон

```bash
# юнит-тесты
go test ./... && go vet ./...

# сборка образов и юнит-тесты в контейнере
docker build --target production -t lab5-auth:ci .
docker build --target test -t lab5-auth:tests .
docker run --rm lab5-auth:tests

# staging + интеграционные тесты — тот же сценарий, что в Actions
export JWT_SECRET="$(openssl rand -hex 32)"
export APP_REVISION=local
docker compose -f staging.compose.yaml up -d --wait
docker run --rm --network host -e STAGING_URL=http://127.0.0.1:8080 \
  -e APP_REVISION=local lab5-auth:tests \
  go test -count=1 -v ./tests/integration/...
docker compose -f staging.compose.yaml down --volumes

# локальное окружение целиком (приложение на http://localhost:8080)
docker compose up -d --build
```

Перед запуском staging остановите локальный Compose, если он занимает порт 8080.

Документация платформ: [GitHub Actions](https://docs.github.com/en/actions),
[Render Blueprints](https://render.com/docs/blueprint-spec),
[Deploy Hooks](https://render.com/docs/deploy-hooks),
[Environment Variables Render](https://render.com/docs/environment-variables).
