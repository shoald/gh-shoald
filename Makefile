.PHONY: build test lint vuln check fmt clean

# make build -> the gh-shoald binary that `gh extension install .` links
build:
	go build

test:
	go test -race ./...

lint:
	golangci-lint run

vuln:
	go tool govulncheck ./...

# make check -> what CI runs, before you push
check:
	go mod tidy -diff
	go vet ./...
	go test -race ./...
	go tool govulncheck ./...
	golangci-lint run

fmt:
	golangci-lint fmt

clean:
	rm -f gh-shoald gh-shoald.exe
