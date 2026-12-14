.PHONY: run test vet check build

run:
	go run ./cmd/bookery

build:
	go build -o bin/bookery ./cmd/bookery

test:
	go test ./...

vet:
	go vet ./...
	@unformatted="$$(gofmt -l .)"; test -z "$$unformatted" || { echo "run gofmt: $$unformatted"; exit 1; }

check: vet test
