GO ?= go
RACE ?= -race

.PHONY: lint test test-pg vuln

lint:
	test -f .golangci.yml || { echo "AC-15: kit .golangci.yml missing (step 2)"; exit 1; }
	golangci-lint run ./...
	$(GO) run ./cmd/housevet ./...

test:
	$(GO) test $(RACE) -shuffle=on -short ./...

test-pg:
	test -n "$$GOKIT_TEST_PG_DSN" || { echo "GO-CI-PG-1: GOKIT_TEST_PG_DSN is empty; start postgres:17 and set it"; exit 1; }
	$(GO) test $(RACE) -shuffle=on ./...

vuln:
	$(GO) run golang.org/x/vuln/cmd/govulncheck@latest ./...
