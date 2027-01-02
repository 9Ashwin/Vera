# syntax=docker/dockerfile:1

FROM golang:1.26-alpine AS builder
WORKDIR /src

RUN apk add --no-cache git ca-certificates

COPY go.mod go.sum ./
RUN go mod download

COPY . .

ARG VERSION=dev
ARG COMMIT_HASH=docker
ARG BUILD_TIME=unknown
ENV CGO_ENABLED=0

RUN go build -trimpath -ldflags "-s -w \
      -X github.com/9Ashwin/vera/internal/version.Version=${VERSION} \
      -X github.com/9Ashwin/vera/internal/version.CommitHash=${COMMIT_HASH} \
      -X github.com/9Ashwin/vera/internal/version.BuildTime=${BUILD_TIME}" \
      -o /out/vera ./cmd/vera \
 && go build -trimpath -ldflags "-s -w \
      -X github.com/9Ashwin/vera/internal/version.Version=${VERSION} \
      -X github.com/9Ashwin/vera/internal/version.CommitHash=${COMMIT_HASH} \
      -X github.com/9Ashwin/vera/internal/version.BuildTime=${BUILD_TIME}" \
      -o /out/sample-commerce ./cmd/sample-commerce

FROM alpine:3.21 AS runtime
RUN apk add --no-cache ca-certificates tzdata poppler-utils curl \
 && adduser -D -u 10001 vera \
 && mkdir -p /app/data/uploads \
 && chown -R vera:vera /app

WORKDIR /app
COPY --from=builder /out/vera /usr/local/bin/vera
COPY --from=builder /out/sample-commerce /usr/local/bin/sample-commerce
COPY --from=builder /src/db/migrations /app/db/migrations
COPY --from=builder /src/testdata /app/testdata

USER vera
EXPOSE 8088 8090
CMD ["/usr/local/bin/vera"]
