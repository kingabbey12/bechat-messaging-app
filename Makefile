SHELL := /bin/bash
GO := go
API_DIR := services/api
WS_DIR := services/ws

.PHONY: tidy api-run ws-run api-build ws-build docker-up docker-down fmt lint

tidy:
	cd $(API_DIR) && $(GO) mod tidy
	cd $(WS_DIR) && $(GO) mod tidy

api-run:
	cd $(API_DIR) && $(GO) run .

ws-run:
	cd $(WS_DIR) && $(GO) run .

api-build:
	cd $(API_DIR) && $(GO) build -o ../../bin/api

ws-build:
	cd $(WS_DIR) && $(GO) build -o ../../bin/ws

docker-up:
	docker compose -f infra/docker-compose.yml up -d

docker-down:
	docker compose -f infra/docker-compose.yml down

fmt:
	$(GO) fmt ./...

lint:
	@echo "Add golangci-lint or staticcheck in CI"
