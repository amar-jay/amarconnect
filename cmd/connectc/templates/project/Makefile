.DEFAULT_GOAL := build

GO ?= go
FLATC ?= flatc
BIN_DIR ?= bin
CONNECTC ?= connectc
CONFIG ?= project.toml
SUDO ?= sudo
BUNDLE_DIR ?= dist
GOARCH ?= $(shell $(GO) env GOARCH)
# A prebuilt connectd, such as connectd-full for QUIC or Tailcat. Empty builds
# the lite connectd from this project's Amarconnect version.
CONNECTD_BIN ?=
AMARCONNECT := github.com/amar-jay/amarconnect
BUNDLE := $(notdir $(CURDIR))-linux-$(GOARCH)$(if $(GOARM),v$(GOARM))
SCHEMAS := $(sort $(wildcard schema/*.fbs))

DAEMONS := $(sort $(patsubst %/main.go,%,$(wildcard *d/main.go)))

.PHONY: build bindings validate units install connectd bundle check-bindings
check-bindings:
	@if [ -n "$(SCHEMAS)" ] && [ ! -d gen ]; then \
		echo "Bindings for schema/*.fbs have not been generated; run make bindings first" >&2; exit 1; \
	fi

build: check-bindings
	@set -e; for daemon in $(DAEMONS); do \
		mkdir -p "$(BIN_DIR)"; \
		$(GO) build -o "$(BIN_DIR)/$$daemon" "./$$daemon"; \
	done

validate:
	BIN_DIR="$(BIN_DIR)" $(CONNECTC) validate --config "$(CONFIG)"

units:
	$(CONNECTC) units --config "$(CONFIG)"

connectd:
	@mkdir -p "$(BIN_DIR)"
	@if [ -n "$(CONNECTD_BIN)" ]; then \
		install -m 0755 "$(CONNECTD_BIN)" "$(BIN_DIR)/connectd"; \
	else \
		$(GO) build -o "$(BIN_DIR)/connectd" $(AMARCONNECT)/cmd/connectd; \
	fi

# Builds as the current user, then elevates only to install files and units.
install: build connectd
	@test -f deploy/systemd/install.sh || { echo "deploy/systemd/install.sh is missing; run make units" >&2; exit 1; }
	$(SUDO) sh deploy/systemd/install.sh "$(abspath $(BIN_DIR))"

# Cross-compiles the daemons and connectd for the robot and packs them with
# deploy/ into $(BUNDLE_DIR)/$(BUNDLE).tar.gz. The robot needs no toolchain:
#   tar -xzf $(BUNDLE).tar.gz && sudo sh $(BUNDLE)/deploy/systemd/install.sh
bundle: check-bindings units
	@set -eu; \
	stage="$(BUNDLE_DIR)/$(BUNDLE)"; \
	rm -rf "$$stage"; mkdir -p "$$stage/bin"; \
	export GOOS=linux GOARCH="$(GOARCH)" CGO_ENABLED=0 $(if $(GOARM),GOARM="$(GOARM)"); \
	for daemon in $(DAEMONS); do \
		$(GO) build -trimpath -o "$$stage/bin/$$daemon" "./$$daemon"; \
	done; \
	if [ -n "$(CONNECTD_BIN)" ]; then \
		install -m 0755 "$(CONNECTD_BIN)" "$$stage/bin/connectd"; \
	else \
		$(GO) build -trimpath -o "$$stage/bin/connectd" $(AMARCONNECT)/cmd/connectd; \
	fi; \
	cp -R deploy "$$stage/deploy"; \
	tar -C "$(BUNDLE_DIR)" -czf "$$stage.tar.gz" "$(BUNDLE)"; \
	rm -rf "$$stage"; \
	echo "OK Created $$stage.tar.gz"; \
	echo "On the robot: tar -xzf $(BUNDLE).tar.gz && sudo sh $(BUNDLE)/deploy/systemd/install.sh"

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
