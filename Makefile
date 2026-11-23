.PHONY: check test build install

# check is the full verification, with the standard Go toolchain only.
check:
	go vet ./...
	test -z "$$(gofmt -l .)" || { gofmt -l .; exit 1; }
	go test -race -count=1 -shuffle=on ./...
	go mod tidy -diff

# test skips the example test, which builds and runs the example project.
test:
	go test -short ./...

build:
	go build -trimpath -o bin/bop .

install:
	go install -trimpath .
