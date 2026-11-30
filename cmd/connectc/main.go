// Command connectc initializes projects and generates build files.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/amar-jay/amarconnect/internal/cliapp"
	"github.com/urfave/cli/v3"
)

const makefile = `.DEFAULT_GOAL := build

GO ?= go
FLATC ?= flatc
BIN_DIR ?= bin
CONNECTC ?= connectc
SCHEMAS := $(sort $(wildcard schema/*.fbs))

DAEMONS := $(sort $(patsubst %/main.go,%,$(wildcard *d/main.go)))

.PHONY: build schema bindings
build:
	@set -e; for daemon in $(DAEMONS); do \
		mkdir -p "$(BIN_DIR)"; \
		$(GO) build -o "$(BIN_DIR)/$$daemon" "./$$daemon"; \
	done

schema:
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
	"$$compiler" --go --gen-object-api -o gen $(SCHEMAS)
bindings: schema
	$(CONNECTC) generate
`

func main() {
	os.Exit(cliapp.Run(&cli.Command{
		Name:  "connectc",
		Usage: "Initialize projects, generate bindings, and create peer certificates",
		Commands: []*cli.Command{initCommand(), generateCommand(), certsCommand(), {
			Name:  "makefile",
			Usage: "Print a Makefile for building daemons and generating bindings",
			Action: func(_ context.Context, cmd *cli.Command) error {
				if cmd.Args().Len() != 0 {
					return fmt.Errorf("makefile takes no arguments")
				}
				_, err := fmt.Fprint(cmd.Writer, makefile)
				return err
			},
		}},
	}, os.Args))
}
