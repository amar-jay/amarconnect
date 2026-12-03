.DEFAULT_GOAL := build

GO ?= go
FLATC ?= flatc
BIN_DIR ?= bin
CONNECTC ?= connectc
CONFIG ?= project.toml
SUDO ?= sudo
SCHEMAS := $(sort $(wildcard schema/*.fbs))

DAEMONS := $(sort $(patsubst %/main.go,%,$(wildcard *d/main.go)))

.PHONY: build bindings validate units install
build:
	@if [ -n "$(SCHEMAS)" ] && [ ! -d gen ]; then \
		echo "Bindings for schema/*.fbs have not been generated; run make bindings first" >&2; exit 1; \
	fi
	@set -e; for daemon in $(DAEMONS); do \
		mkdir -p "$(BIN_DIR)"; \
		$(GO) build -o "$(BIN_DIR)/$$daemon" "./$$daemon"; \
	done

validate:
	BIN_DIR="$(BIN_DIR)" $(CONNECTC) validate --config "$(CONFIG)"

units:
	$(CONNECTC) units --config "$(CONFIG)"

# Builds as the current user, then elevates only to install files and units.
install: build
	@test -f deploy/systemd/install.sh || { echo "deploy/systemd/install.sh is missing; run make units" >&2; exit 1; }
	$(SUDO) sh deploy/systemd/install.sh "$(abspath $(BIN_DIR))"

bindings:
	@set -eu; test -n "$(SCHEMAS)" || { echo "No FlatBuffers schemas found in schema/" >&2; exit 1; }; \
	compiler="$(FLATC)"; \
	if ! command -v "$$compiler" >/dev/null 2>&1; then \
		if [ "$$compiler" != flatc ]; then \
			echo "FlatBuffers compiler not found: $$compiler" >&2; exit 1; \
		fi; \
		compiler="$(abspath $(BIN_DIR))/flatc"; \
		if [ ! -x "$$compiler" ]; then \
			if [ "$$(uname -s)/$$(uname -m)" != Linux/x86_64 ]; then \
				echo "Automatic flatc installation supports Linux x86-64. Set FLATC=/path/to/flatc." >&2; exit 1; \
			fi; \
			tmp=$$(mktemp -d); \
			trap 'rm -rf -- "$$tmp"' EXIT; \
			curl -fsSL https://github.com/google/flatbuffers/releases/download/v23.5.26/Linux.flatc.binary.g%2B%2B-10.zip -o "$$tmp/flatc.zip"; \
			(cd "$$tmp" && echo "9f77372f8e950c2976033196733a8bb91fd5495b578b82c8f1648f68bfb59922  flatc.zip" | sha256sum -c -); \
			unzip -q "$$tmp/flatc.zip" flatc -d "$$tmp"; \
			"$$tmp/flatc" --version; \
			install -D -m 0755 "$$tmp/flatc" "$$compiler"; \
		fi; \
	fi; \
	FLATC="$$compiler" BIN_DIR="$(BIN_DIR)" $(CONNECTC) generate --config "$(CONFIG)"
