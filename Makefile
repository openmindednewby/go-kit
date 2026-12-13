GO ?= go
RACE ?= -race

.PHONY: lint test vuln

lint:
	test -f .golangci.yml || { echo "AC-15: kit .golangci.yml missing (step 2)"; exit 1; }
	golangci-lint run ./...
	$(GO) run ./cmd/housevet ./...

test:
	$(GO) test $(RACE) -shuffle=on -short ./...

vuln:
	$(GO) run golang.org/x/vuln/cmd/govulncheck@latest ./...
