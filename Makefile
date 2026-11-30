GO ?= go
BIN_DIR ?= bin
FLATC ?= flatc
FULL_MODULES := internal/transport/quic internal/transport/tailcat cmd/connectd/full cmd/relayd
COMMANDS := $(patsubst cmd/%/,%,$(filter-out cmd/relayd/,$(wildcard cmd/*/)))

.PHONY: all build connectd-lite connectd-full relayd test vet fmt tidy schema clean help

all: build

build:
ifeq ($(strip $(COMMANDS)),)
	@echo "No binaries defined yet. Add executable packages under cmd/<name>/."
else
	@mkdir -p "$(BIN_DIR)"
	@set -e; for command in $(COMMANDS); do \
		echo "Building $$command"; \
		$(GO) build -o "$(BIN_DIR)/$$command" "./cmd/$$command"; \
	done
endif

connectd-lite:
	@mkdir -p "$(BIN_DIR)"
	$(GO) build -o "$(BIN_DIR)/connectd-lite" ./cmd/connectd

connectd-full:
	@mkdir -p "$(BIN_DIR)"
	GOWORK=off $(GO) -C cmd/connectd/full build -o "$(abspath $(BIN_DIR))/connectd-full" .

relayd:
	@mkdir -p "$(BIN_DIR)"
	GOWORK=off $(GO) -C cmd/relayd build -o "$(abspath $(BIN_DIR))/relayd" .

test:
	@set -e; for module in $(FULL_MODULES); do \
		GOWORK=off $(GO) -C "$$module" test ./...; \
	done

vet:
	@set -e; for module in $(FULL_MODULES); do \
		GOWORK=off $(GO) -C "$$module" vet ./...; \
	done

fmt:
	$(GO) fmt ./...

tidy:
	$(GO) mod tidy

schema:
	@set -eu; \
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
	"$$compiler" --go -o api api/*.fbs

clean:
	rm -rf -- "$(BIN_DIR)"

help:
	@echo "build  Build cmd/<name>/ packages into $(BIN_DIR)/ (default)"
	@echo "connectd-lite  Build connectd-lite with Unix and TCP/TLS"
	@echo "connectd-full  Build connectd-full with QUIC and Tailcat (Go 1.27.4+)"
	@echo "relayd  Build the standalone DERP relay (Go 1.27.4+)"
	@echo "test   Run Go tests in the QUIC, Tailcat, full broker, and relay modules"
	@echo "vet    Run Go static checks in the QUIC, Tailcat, full broker, and relay modules"
	@echo "fmt    Format Go packages"
	@echo "tidy   Update module dependencies"
	@echo "schema Regenerate FlatBuffers bindings (downloads flatc on Linux x86-64 if missing)"
	@echo "clean  Remove built binaries"
