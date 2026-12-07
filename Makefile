BINARY_NAME := skillshare-dl
BUILD_DIR   := dist
VERSION     ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS     := -s -w -X main.version=$(VERSION)

# Target platform for `make dist-one` (defaults to this machine).
GOOS   ?= $(shell go env GOOS)
GOARCH ?= $(shell go env GOARCH)
EXT    := $(if $(filter windows,$(GOOS)),.exe,)

.PHONY: all build test vet fmt-check check clean build-all dist-one

all: check build

# Build for this machine as ./skillshare-dl
build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o $(BINARY_NAME)$(EXT) .

test:
	go test -race ./...

vet:
	go vet ./...

fmt-check:
	@out="$$(gofmt -l .)"; if [ -n "$$out" ]; then echo "Files need gofmt:"; echo "$$out"; exit 1; fi

check: fmt-check vet test

# One release binary: dist/skillshare-dl-<os>-<arch>[.exe]
dist-one:
	mkdir -p $(BUILD_DIR)
	CGO_ENABLED=0 GOOS=$(GOOS) GOARCH=$(GOARCH) go build -trimpath -ldflags "$(LDFLAGS)" \
		-o $(BUILD_DIR)/$(BINARY_NAME)-$(GOOS)-$(GOARCH)$(EXT) .

# All release binaries
build-all:
	$(MAKE) dist-one GOOS=linux GOARCH=amd64
	$(MAKE) dist-one GOOS=linux GOARCH=arm64
	$(MAKE) dist-one GOOS=darwin GOARCH=amd64
	$(MAKE) dist-one GOOS=darwin GOARCH=arm64
	$(MAKE) dist-one GOOS=windows GOARCH=amd64

clean:
	rm -rf $(BUILD_DIR)
