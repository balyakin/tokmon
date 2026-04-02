BINARY := tokmon

.PHONY: build test run lint tidy

build:
	go build -o $(BINARY) .

test:
	go test ./...

run:
	go run .

lint:
	go test ./...

tidy:
	go mod tidy
