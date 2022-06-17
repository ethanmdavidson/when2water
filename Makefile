# This makefile doesn't really orchestrate anything. Instead, it's
# simply meant to be a library of commands, to help me remember them;
# and also as a shortcut for commands that are commonly used together.

.PHONY: check build run clean prep

# these are automated checks that can be completed quickly
# (should be <1s when caches are pre-populated)
check:
	go mod tidy
	go fmt ./...
	go vet ./...
	staticcheck ./...
	go test -cover ./...

# these are more exhaustive checks that take longer to run
test:
	go test -cover ./...
	./scripts/fuzzAll.sh

build:
	mkdir -p bin
	go build -trimpath -o=./bin/ ./cmd/...

run: build
	./bin/loadData -debug -pretty -daemon=false

clean:
	go clean -cache -r
	rm -rf ./bin
	# when2water.db file will not be automatically deleted.
	# remove that file manually for a full reset.

# `make prep` sets up the local environment for development.
# It's not really meant to do everything for you, it's really
# just a list of dependencies
prep:
	## Required for compilation
	sudo apt install build-essential # build-essential is required for cgo (which is required by sqlite)
	## Useful for other operations
	go install honnef.co/go/tools/cmd/staticcheck@latest # staticcheck: grants -1 flexibility and +5 sanity
	sudo apt install sqlite3 # sqlite cli, for manually looking at the db

