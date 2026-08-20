.PHONY: test fmt build

test:
	go test ./...

fmt:
	gofmt -w ./cmd ./internal

build:
	CGO_ENABLED=0 go build -o bin/exporter ./cmd/exporter
