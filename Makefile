GO ?= go
GOFMT ?= gofmt
GOLANGCI_LINT ?= golangci-lint
GOVULNCHECK ?= govulncheck

.PHONY: fmt fmt-check lint vuln test selfcheck contract build check

fmt:
	@find . -type f -name '*.go' -not -path './.git/*' -print0 | xargs -0 $(GOFMT) -w

fmt-check:
	@out="$$(find . -type f -name '*.go' -not -path './.git/*' -print0 | xargs -0 $(GOFMT) -l)"; \
	if [ -n "$$out" ]; then printf '%s\n' "$$out"; exit 1; fi

lint:
	$(GOLANGCI_LINT) config verify
	$(GO) vet ./...
	$(GOLANGCI_LINT) run ./...

vuln:
	$(GOVULNCHECK) ./...

test:
	$(GO) test -race -shuffle=on -coverprofile=coverage.out ./...
	$(GO) run ./cmd/checkcoverage 80

selfcheck:
	$(GO) run ./cmd/crap4go check --coverprofile coverage.out

contract:
	$(GO) test ./internal/contract/ -count=1

build:
	$(GO) build -trimpath ./...

check: fmt-check lint vuln test selfcheck contract build
