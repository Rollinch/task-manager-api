.PHONY: test build run

test:
	go test ./...

build:
	go build ./cmd/api

run:
	go run ./cmd/api
