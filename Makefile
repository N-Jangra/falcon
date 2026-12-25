BIN      := bin
PKGS     := ./internal/... ./pkg/...
OUT      := coverage
SERVER   ?= server.yaml
CLIENT   ?= client.yaml
HOST     ?= localhost,127.0.0.1
DAYS     ?= 365

.DEFAULT_GOAL := help
.PHONY: help build test race cover vet fmt fmt-check check e2e load bench profile certs hash run-server run-client clean

help: ## List the targets
	@awk -F':.*## ' '/^[a-z0-9-]+:.*## / {printf "  %-12s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

build: ## Build the four programs into bin/
	go build -o $(BIN)/ ./cmd/...

test: ## Run the tests
	go test ./...

race: ## Run the tests with the race detector
	go test -race -count=1 ./...

cover: ## Coverage by package, and an HTML report in coverage/
	mkdir -p $(OUT)
	go test -count=1 -coverprofile=$(OUT)/cover.out $(PKGS)
	go tool cover -func=$(OUT)/cover.out | tail -1
	go tool cover -html=$(OUT)/cover.out -o $(OUT)/index.html

vet: ## Run go vet
	go vet ./...

fmt: ## Format the code
	gofmt -w cmd internal pkg

fmt-check: ## Fail if any file needs formatting
	@test -z "$$(gofmt -l cmd internal pkg)" || { gofmt -l cmd internal pkg; exit 1; }

check: fmt-check vet race build ## Everything to run before committing

e2e: build ## Test the built programs against a real FTP server
	bash scripts/e2e.sh

load: ## 60 sessions at once, checking for leaks
	go test -count=1 -run LoadAndLeaks -v ./internal/tunnel | grep -v ^time=

bench: ## Measure download speed through the tunnel
	go test -run XXX -bench . -benchmem ./internal/tunnel

profile: ## CPU and memory profiles of downloads, in coverage/
	mkdir -p $(OUT)
	go test -run XXX -bench . -benchtime 5s -cpuprofile $(OUT)/cpu.out -memprofile $(OUT)/mem.out -o $(OUT)/tunnel.test ./internal/tunnel
	go tool pprof -top -nodecount 12 $(OUT)/tunnel.test $(OUT)/cpu.out
	go tool pprof -top -nodecount 8 -sample_index=alloc_space $(OUT)/tunnel.test $(OUT)/mem.out

certs: build ## Make cert.pem and key.pem (HOST=name,ip DAYS=n)
	$(BIN)/tlsgen --host "$(HOST)" --days $(DAYS)

hash: build ## Make a password hash
	@$(BIN)/hashpw

run-server: build ## Run the server (SERVER=server.yaml)
	$(BIN)/server --config $(SERVER)

run-client: build ## Run the client (CLIENT=client.yaml)
	$(BIN)/client --config $(CLIENT)

clean: ## Remove built programs
	rm -rf $(BIN) $(OUT)
