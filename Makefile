GO ?= go
BIN_DIR ?= bin
PROTOC ?= protoc
PROTOC_GEN_GO_VERSION := v1.36.12
PROTOC_GEN_GO_GRPC_VERSION := v1.6.2
COMMANDS := $(patsubst cmd/%/,%,$(wildcard cmd/*/))

.PHONY: all build test vet fmt tidy proto tools clean help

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

tools:
	GOBIN="$(abspath $(BIN_DIR))" $(GO) install google.golang.org/protobuf/cmd/protoc-gen-go@$(PROTOC_GEN_GO_VERSION)
	GOBIN="$(abspath $(BIN_DIR))" $(GO) install google.golang.org/grpc/cmd/protoc-gen-go-grpc@$(PROTOC_GEN_GO_GRPC_VERSION)

proto: tools
	$(PROTOC) --plugin=protoc-gen-go="$(abspath $(BIN_DIR))/protoc-gen-go" \
		--plugin=protoc-gen-go-grpc="$(abspath $(BIN_DIR))/protoc-gen-go-grpc" \
		--go_out=. --go_opt=paths=source_relative \
		--go-grpc_out=. --go-grpc_opt=paths=source_relative \
		api/connect/v1/*.proto

clean:
	rm -rf -- "$(BIN_DIR)"

help:
	@echo "build  Build cmd/<name>/ packages into $(BIN_DIR)/ (default)"
	@echo "test   Run all tests"
	@echo "vet    Run Go static checks"
	@echo "fmt    Format Go packages"
	@echo "tidy   Update module dependencies"
	@echo "proto  Install pinned generators and regenerate protobuf bindings (requires protoc)"
	@echo "tools  Install pinned protobuf generators into $(BIN_DIR)/"
	@echo "clean  Remove built binaries"
