VERSION := $(shell git describe --always --dirty)
LDFLAGS := -X github.com/AaronMachin/inout/internal/version.Version=$(VERSION)
BIN     := bin/inout
DEST    := $(HOME)/.local/bin

.PHONY: build install test lint

build:
	go build -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/inout

# install puts the build in ~/.local/bin, then has any running server
# swapped for it. Tabs keep running.
install: build
	mkdir -p $(DEST)
	rm -f $(DEST)/inout
	install -m 755 $(BIN) $(DEST)/inout
	$(DEST)/inout restart

test:
	go test -race ./...

lint:
	go vet ./...
