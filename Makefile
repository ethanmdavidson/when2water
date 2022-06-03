# This makefile doesn't really orchestrate anything. Instead, it's
# simply meant to be a library of commands, to help me remember them;
# and also as a shortcut for commands that are commonly used together.

.PHONY: check tidy build clean

check:
	go fmt
	go vet

tidy:
	go mod tidy

build:
	go build

run: build
	./when2water

clean:
	go clean
