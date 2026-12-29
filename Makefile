GO ?= go
BIN := outfitter

.PHONY: all build test vet lint docs-check check run clean race release-build release

all: check build

build:
	$(GO) build -o $(BIN) ./cmd/outfitter

test:
	$(GO) test ./...

race:
	$(GO) test -race ./...

vet:
	$(GO) vet ./...

lint:
	$(GO) tool github.com/golangci/golangci-lint/v2/cmd/golangci-lint run

docs-check:
	$(GO) run ./internal/tools/docscheck .

check: vet lint docs-check test

run:
	$(GO) run ./cmd/outfitter $(ARGS)

# Both need a clean master that is pushed. See "Releasing" in CONTRIBUTING.md.
release-build:
	$(GO) run ./internal/tools/release build "$(VERSION)"

release:
	$(GO) run ./internal/tools/release publish "$(VERSION)" "$(NOTES)"

clean:
	rm -f $(BIN)
