# This makefile doesn't really orchestrate anything. Instead, it's
# simply meant to be a library of commands, to help me remember them;
# and also as a shortcut for commands that are commonly used together.

.PHONY: check tidy build clean prep

check:
	go fmt
	go vet
	staticcheck

tidy:
	go mod tidy

build:
	mkdir bin
	go build -trimpath -o=./bin/ ./cmd/...

run: build
	./bin/server

clean:
	go clean

# `make prep` sets up the local environment for development.
# It's not really meant to do everything for you, it's really
# just a list of dependencies
prep:
	# build-essential is required for cgo (which is required by sqlite)
	sudo apt install build-essential
	go install honnef.co/go/tools/cmd/staticcheck@latest
