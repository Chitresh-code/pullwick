BIN := bin/pullwick

.PHONY: build test e2e check install clean

build:
	go build -o $(BIN) ./cmd/pullwick

test:
	go vet ./...
	go test ./...

e2e: build
	test/e2e.sh

check: test e2e

install:
	go install ./cmd/pullwick

clean:
	rm -rf bin
