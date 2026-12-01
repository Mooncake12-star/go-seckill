.PHONY: all build fmt vet test race cover run-api run-consumer benchinit up down clean

BIN := bin
LDFLAGS := -s -w

all: fmt vet test build

fmt:
	gofmt -s -w .

vet:
	go vet ./...

test:
	go test ./... -count=1

race:
	go test -race ./... -count=1

cover:
	go test ./... -coverprofile=coverage.out -count=1
	go tool cover -func=coverage.out

build:
	mkdir -p $(BIN)
	go build -ldflags "$(LDFLAGS)" -o $(BIN)/api ./cmd/api
	go build -ldflags "$(LDFLAGS)" -o $(BIN)/consumer ./cmd/consumer

run-api:
	go run ./cmd/api

run-consumer:
	go run ./cmd/consumer

benchinit:
	go run ./cmd/benchinit -users 2000 -out scripts/wrk/tokens.txt

up:
	docker compose -f deployments/docker-compose.yml up -d

down:
	docker compose -f deployments/docker-compose.yml down

clean:
	rm -rf $(BIN) coverage.out
