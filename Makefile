.PHONY: check build

check:
	go vet ./...
	test -z "$$(gofmt -l .)" || { gofmt -l .; exit 1; }
	go test -race -count=1 -shuffle=on ./...
	go mod tidy -diff

build:
	go build -o bin/bop .
