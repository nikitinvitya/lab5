# syntax=docker/dockerfile:1

# base: сборка бинарника и исходники для тестового образа
FROM golang:1.26-alpine AS base
ENV CGO_ENABLED=0 GOFLAGS=-mod=readonly
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server

# test: инструменты Go и исходники, включая юнит- и интеграционные тесты
FROM base AS test
CMD ["go", "test", "-count=1", "./..."]

# production: минимальный образ приложения без исходников и компилятора
FROM alpine:3.21 AS production
RUN addgroup -S app && adduser -S -G app app
WORKDIR /app
COPY --from=base --chown=app:app /out/server /app/server
USER app
EXPOSE 8080
CMD ["/app/server"]
