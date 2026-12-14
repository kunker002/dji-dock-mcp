VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: all web build run sim test docker clean

all: web build

web:
	cd web && npm ci && npm run build

build:
	CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o bin/dji-dock-mcp ./cmd/dji-dock-mcp
	CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o bin/dock-simulator ./cmd/dock-simulator

run: build
	./bin/dji-dock-mcp

sim:
	go run ./cmd/dock-simulator

test:
	go test ./...

docker:
	docker build -t dji-dock-mcp:$(VERSION) .

clean:
	rm -rf bin web/dist/assets web/dist/index.html web/dist/favicon.svg
