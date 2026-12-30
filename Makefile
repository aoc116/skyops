SHELL := /bin/bash

APP_NAME := xiagaoxiagmu
BACKEND_DIR := backend
FRONTEND_DIR := frontend

BINARY_DIR := bin
BINARY_NAME := $(APP_NAME)

VERSION ?= 0.1.0
COMMIT ?= development

GO := go
NPM := npm

.PHONY: help tidy build build-linux test clean \
        frontend-install frontend-build \
        dev-backend dev-frontend \
        check

help:
	@echo "Available commands:"
	@echo "  make tidy             - Go dependency tidy"
	@echo "  make build            - Build backend binary"
	@echo "  make build-linux      - Build Linux AMD64 binary"
	@echo "  make test             - Run backend tests"
	@echo "  make frontend-install - Install frontend dependencies"
	@echo "  make frontend-build   - Build frontend"
	@echo "  make check            - Check backend and frontend"
	@echo "  make clean            - Remove build artifacts"

tidy:
	cd $(BACKEND_DIR) && $(GO) mod tidy

build:
	mkdir -p $(BINARY_DIR)
	cd $(BACKEND_DIR) && $(GO) build \
		-trimpath \
		-ldflags "-s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT)" \
		-o ../$(BINARY_DIR)/$(BINARY_NAME) \
		./cmd/server

build-linux:
	mkdir -p $(BINARY_DIR)
	cd $(BACKEND_DIR) && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) build \
		-trimpath \
		-ldflags "-s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT)" \
		-o ../$(BINARY_DIR)/$(BINARY_NAME)-linux-amd64 \
		./cmd/server

test:
	cd $(BACKEND_DIR) && $(GO) test ./...

frontend-install:
	cd $(FRONTEND_DIR) && $(NPM) install

frontend-build:
	cd $(FRONTEND_DIR) && $(NPM) run build

dev-backend:
	cd $(BACKEND_DIR) && $(GO) run ./cmd/server

dev-frontend:
	cd $(FRONTEND_DIR) && $(NPM) run dev

check: tidy test build frontend-build

clean:
	rm -rf $(BINARY_DIR)
	rm -rf $(FRONTEND_DIR)/dist
	rm -rf $(FRONTEND_DIR)/node_modules
