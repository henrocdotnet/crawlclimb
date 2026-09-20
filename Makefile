BINARY   := crawlclimb
VERSION  ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS  := -ldflags "-X main.version=$(VERSION)"
GOFILES  := $(shell find . -name '*.go' -not -path './.temp/*')

.PHONY: all build install test e2e e2e-live vet fmt fmt-check lint clean smoke

all: build

build:
	go build $(LDFLAGS) -o $(BINARY) .

install:
	go install $(LDFLAGS) .

test:
	go test ./...

# End-to-end tests against a stub Crawlbase server. No tokens, no credits.
e2e:
	go test ./e2e/ -count=1

# End-to-end tests against the real API. Needs CRAWLBASE_TOKEN
# (and CRAWLBASE_JS_TOKEN for the screenshot check); costs a few credits.
e2e-live:
	go test -tags live ./e2e/ -count=1 -run Live

vet:
	go vet ./...

fmt:
	gofmt -w $(GOFILES)

fmt-check:
	@out="$$(gofmt -l $(GOFILES))"; \
	if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

lint:
	golangci-lint run

clean:
	rm -f $(BINARY)
	rm -rf dist

# Live smoke test. Requires CRAWLBASE_TOKEN (and CRAWLBASE_JS_TOKEN for JS paths).
smoke: build
	./$(BINARY) markdown https://example.com
	./$(BINARY) storage count
