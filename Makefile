.PHONY: build test lint release

build:
	go build ./...

test:
	go test -race ./...

lint:
	go vet ./...

release:
	goreleaser release --snapshot --clean
