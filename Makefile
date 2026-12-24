.PHONY: build test
build:
	go build -o bin/agent-mcp ./cmd/agent-mcp

test:
	go test -count=1 ./...
	go vet ./...
