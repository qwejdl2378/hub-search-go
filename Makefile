.PHONY: go-build go-install go-clean
# Go: Build binary
go-build:
	go build -o hub-search main.go search.go clean.go verify.go task.go r2.go

# Go: Install binary globally
go-install:
	go install

# Go: Clean build artifacts
go-clean:
	go clean
	rm -f hub-search

