GO ?= go
BIN_DIR ?= bin
FLATC ?= flatc
COMMANDS := $(patsubst cmd/%/,%,$(wildcard cmd/*/))

.PHONY: all build test vet fmt tidy schema clean help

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

test:
	$(GO) test ./...

vet:
	$(GO) vet ./...

fmt:
	$(GO) fmt ./...

tidy:
	$(GO) mod tidy

schema:
	$(FLATC) --go -o api api/message.fbs

clean:
	rm -rf -- "$(BIN_DIR)"

help:
	@echo "build  Build cmd/<name>/ packages into $(BIN_DIR)/ (default)"
	@echo "test   Run all tests"
	@echo "vet    Run Go static checks"
	@echo "fmt    Format Go packages"
	@echo "tidy   Update module dependencies"
	@echo "schema Regenerate FlatBuffers bindings (requires flatc)"
	@echo "clean  Remove built binaries"
