# syntax=docker/dockerfile:1

# One image ships both binaries; compose picks which to run per service.
FROM golang:1.25 AS build
WORKDIR /src

# Cache modules first.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
# cgo-free (modernc.org/sqlite) → fully static binaries, no libc needed.
ENV CGO_ENABLED=0
RUN go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api \
 && go build -trimpath -ldflags="-s -w" -o /out/cli ./cmd/cli

# distroless/static ships CA certs (needed for GitHub HTTPS) and nothing else.
FROM gcr.io/distroless/static-debian12
COPY --from=build /out/api /app/api
COPY --from=build /out/cli /app/cli

WORKDIR /data
EXPOSE 8080
# Default to the read-only API; override `command` for the CLI/daemon.
ENTRYPOINT ["/app/api"]
