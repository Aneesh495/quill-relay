SHELL := /bin/bash
VERSION ?= dev
SOURCE ?= $(shell git rev-parse HEAD)
ZONEINFO ?= $(shell go env GOROOT)/lib/time/zoneinfo.zip
export ZONEINFO

.PHONY: bootstrap build studio demo test browser acceptance verify release diagrams

bootstrap:
	npm ci --ignore-scripts
	$(MAKE) build

build:
	npm run build
	mkdir -p bin
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=$(VERSION)" -o bin/quill ./cmd/quill

studio: build
	scripts/local-db bin/quill serve -mode sandbox -demo -at 2026-03-12T14:00:00Z

demo: build
	scripts/local-db bin/quill demo

test:
	npm run build
	node --test scripts/studio-refresh.test.mjs scripts/local-db.test.mjs
	scripts/local-db go test ./...
	go vet ./...

browser: build
	scripts/local-db npm run browser

acceptance: build
	mkdir -p evidence
	scripts/local-db bin/quill acceptance "$(SOURCE)" evidence/quill-relay-acceptance.json.gz

verify:
	bin/quill verify "$(SOURCE)" evidence/quill-relay-acceptance.json.gz

release:
	scripts/request-release "$(VERSION)"

diagrams:
	scripts/render-diagrams
