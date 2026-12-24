.PHONY: build test
build:
	go build -o bin/agent-mcp ./cmd/agent-mcp
	go build -o bin/agentctl ./cmd/agentctl

test:
	go test -count=1 ./...
	go vet ./...
