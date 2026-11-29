FROM golang:1.26-bookworm AS build
ENV CGO_ENABLED=0
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go test ./internal/store && go build -o /bin/sqlitefs ./cmd/sqlitefs && go build -o /bin/s3bench ./cmd/s3bench

FROM debian:bookworm-slim AS runtime
RUN apt-get update && apt-get install -y --no-install-recommends fuse3 ca-certificates && rm -rf /var/lib/apt/lists/*
COPY --from=build /bin/sqlitefs /bin/s3bench /usr/local/bin/
COPY scripts/check-mount.sh /usr/local/bin/check-mount
RUN mkdir -p /mnt/sqlite /data && chmod +x /usr/local/bin/check-mount
CMD ["sqlitefs", "/mnt/sqlite", "-f", "-s"]

FROM debian:bookworm-slim AS bench
RUN apt-get update && apt-get install -y --no-install-recommends s3fs fuse python3 && rm -rf /var/lib/apt/lists/*
COPY --from=build /bin/s3bench /usr/local/bin/s3bench
ADD --checksum=sha256:729688b6bc283653ea70f1b2b6406409ec1460065161c680f3b98b185d4bf364 --chmod=0755 https://github.com/kahing/goofys/releases/download/v0.24.0/goofys /usr/local/bin/goofys
COPY scripts/ /usr/local/share/lab/
CMD ["sh", "/usr/local/share/lab/benchmark.sh"]

FROM runtime AS sqlitefs
