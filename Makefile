BIN := bin/pullwick
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -X github.com/Chitresh-code/pullwick/internal/cli.Version=$(VERSION)

.PHONY: build test e2e check install clean

build:
	go build -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/pullwick

test:
	go vet ./...
	go test ./...

e2e: build
	test/e2e.sh

check: test e2e

install:
	go install -ldflags "$(LDFLAGS)" ./cmd/pullwick

clean:
	rm -rf bin
