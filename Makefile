.PHONY: build check fmt lint test vuln

build:
	go build -o shared-sheets-go .
	chmod 700 shared-sheets-go

fmt:
	go tool -modfile=tools/go.mod golangci-lint fmt ./...

lint:
	go mod verify
	go mod tidy -diff
	cd tools && go mod verify && go mod tidy -diff
	go tool -modfile=tools/go.mod golangci-lint run ./...

test:
	go test -race -count=1 ./...

# Requires access to the Go vulnerability database.
vuln:
	go tool -modfile=tools/go.mod govulncheck ./...

check: lint test vuln
	go build ./...
