# This makefile doesn't really orchestrate anything, since cargo is used
# for building and dependency management. Instead, this makefile is
# simply meant to be a library of commands, to help me remember them;
# and also as a shortcut for commands that are commonly used together.

.phony: check
check: # automatically verify code correctness, as much as possible.
	cargo fmt
	cargo check
	cargo clippy
	cargo test

.phony: prep
prep: # install everything required to build this project. Requires rustup and cargo.
	sudo apt-get install libssl-dev
	rustup component add rustfmt
	rustup component add clippy
