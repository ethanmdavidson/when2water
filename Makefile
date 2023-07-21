# This makefile doesn't really orchestrate anything. Instead, it's
# simply meant to be a library of commands, to help me remember them;
# and also as a shortcut for commands that are commonly used together.

# these are automated checks that can be completed quickly
# (should be <1s when caches are already populated)
check: phony
	go mod tidy
	go fmt ./...
	go vet ./...
	staticcheck -checks="all" -tests ./...

# these are more exhaustive checks that take longer to run
test: check phony
	go test -cover -race ./...

fuzz: test phony
	./scripts/fuzzAll.sh 5

build: phony
	mkdir -p bin
	go build -trimpath --tags="sqlite_foreign_keys,sqlite_omit_load_extension" \
		-ldflags="-s -w" -o=./bin/ ./cmd/...
	# Executable Sizes:
	du -h bin/*

run: build phony
	./bin/loader -debug -pretty -daemon=false

clean: phony
	go clean -cache -r
	rm -rf ./bin
	# when2water.db file will not be automatically deleted.
	# remove that file manually for a full reset.

# `make prep` sets up the local environment for development.
# It's not really meant to do everything for you, it's really
# just a list of all dependencies that aren't covered by go.mod
prep: phony
	## Required for compilation
	sudo apt install build-essential # build-essential is required for cgo (which is required by sqlite)
	go install github.com/Joker/jade/cmd/jade@latest # used for embedding html pages
	## Useful for other operations
	go install honnef.co/go/tools/cmd/staticcheck@latest # grants -1 flexibility and +5 sanity
	sudo apt install sqlite3 # sqlite cli, for working with the db
	go install go.k6.io/k6@latest # for load testing

# Installs the loader on this machine
install: build phony
	sudo systemctl stop when2water-loader.service
	sudo mkdir -p /var/local/when2water/
	sudo cp ./bin/loader /usr/local/bin/
	sudo chown root:root /usr/local/bin/loader
	sudo cp ./cmd/loader/when2water-loader.service /etc/systemd/system/
	sudo chown root:root /etc/systemd/system/when2water-loader.service
	sudo systemctl daemon-reload
	sudo systemctl enable when2water-loader.service
	sudo systemctl start when2water-loader.service
	# use `systemctl edit when2water-loader.service` to set environment variables (e.g. sentry DSN)

# Uninstalls the load from this machine
uninstall: phony
	sudo rm /usr/local/bin/loader
	sudo rm /etc/systemd/system/when2water-loader.service
	# Data in /var/local/when2water/ not automatically deleted.
	# Remove that folder manually for a full uninstall.

# Deploys the server to fly
deploy: phony
	# I'm not sure this is correct, it doesn't seem to be working
	fly deploy

upgrade: phony
	go get -u ./...
	go mod tidy

# instead of listing every target in .PHONY, we create one
# 'phony' target which all the other targets depend on.
# This saves me from having to remember to add each new target
# to the .PHONY list, and is a little cleaner than putting
# `.PHONY: target` before each target
.PHONY: phony
phony:
