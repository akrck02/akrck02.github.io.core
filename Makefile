# Two binaries over one SQLite store: a read-only API and a writer CLI.
BIN := bin
API := $(BIN)/api
CLI := $(BIN)/cli
GOFLAGS :=

IMAGE := akrck-core

.PHONY: all build api cli run-api test vet fmt tidy clean docker docker-up docker-down

all: build

build: api cli

api: ## build the read-only API server
	go build $(GOFLAGS) -o $(API) ./cmd/api

cli: ## build the writer/admin CLI
	go build $(GOFLAGS) -o $(CLI) ./cmd/cli

run-api: api ## build and run the API
	./$(API)

test: ## run the test suite (race detector)
	go test -race ./...

vet:
	go vet ./...

fmt:
	gofmt -w .

tidy:
	go mod tidy

docker: ## build the container image (both binaries)
	docker build -t $(IMAGE) .

docker-up: ## start api + sync via compose
	docker compose up -d --build

docker-down:
	docker compose down

clean:
	rm -rf $(BIN)
