# Сборка бинарников: server — приложение, deploy — скрипт прод-выката.
FROM golang:1.26.4-bookworm AS build
WORKDIR /src
ENV CGO_ENABLED=0 GOFLAGS=-buildvcs=false
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server \
    && go build -trimpath -ldflags="-s -w" -o /out/deploy ./cmd/deploy

# Образ для тестов: исходники + тулчейн, используется в CI.
FROM build AS test
RUN gofmt -l . | tee /tmp/gofmt.out && test ! -s /tmp/gofmt.out
CMD ["go", "test", "-count=1", "./..."]

# Продакшн-образ: только бинарник приложения, запуск от непривилегированного
# пользователя. Последняя стадия — её собирает Render.
FROM alpine:3.22 AS production
RUN addgroup -S app && adduser -S -G app app
COPY --from=build /out/server /usr/local/bin/server
USER app
EXPOSE 8080
CMD ["server"]
