.DEFAULT_GOAL := help

STATICCHECK := honnef.co/go/tools/cmd/staticcheck@v0.8.2
GOVULNCHECK := golang.org/x/vuln/cmd/govulncheck@v1.10.0
GITLEAKS := github.com/zricethezav/gitleaks/v8@v8.30.1
DEADCODE := golang.org/x/tools/cmd/deadcode@v0.53.0

.PHONY: help test test-race vet staticcheck deadcode vulncheck secrets tidy tidy-check fmt hygiene verify-drive-test check

help:
	@printf '%s\n' \
		'Available targets:' \
		'  help        Print available targets (default).' \
		'  test        Run unit tests.' \
		'  test-race   Run tests with the race detector.' \
		'  vet         Run go vet.' \
		'  staticcheck Run staticcheck.' \
		'  deadcode    Fail on any function the binary cannot reach.' \
		'  vulncheck  Fail on known vulnerabilities in code the binary reaches.' \
		'  secrets     Scan the full git history for secrets with gitleaks.' \
		'  tidy        Tidy go.mod and go.sum.' \
		'  tidy-check  Fail if go.mod or go.sum need tidying.' \
		'  fmt         Fail if any file needs gofmt.' \
		'  hygiene     Fail on missing docs, tracked secrets or forbidden files.' \
		'  check       Run tidy, fmt, hygiene, vet, staticcheck, deadcode, vulncheck, secrets, unit tests, and race tests (GOWORK=off).'

test:
	GOWORK=off go test ./...

test-race:
	GOWORK=off go test -race ./...

vet:
	GOWORK=off go vet ./...

staticcheck:
	GOWORK=off go run $(STATICCHECK) ./...

deadcode:
	@set -e; \
	unreachable="$$(GOWORK=off go run $(DEADCODE) ./...)"; \
	if [ -n "$$unreachable" ]; then echo "$$unreachable"; exit 1; fi

vulncheck:
	GOWORK=off go run $(GOVULNCHECK) ./...

secrets:
	GOWORK=off go run $(GITLEAKS) git . --no-banner --redact

tidy:
	GOWORK=off go mod tidy

tidy-check: tidy
	git diff --exit-code -- go.mod go.sum

fmt:
	@set -e; \
	unformatted="$$(gofmt -l .)"; \
	if [ -n "$$unformatted" ]; then echo "$$unformatted"; exit 1; fi

hygiene:
	bash scripts/hygiene.sh

verify-drive-test:
	bash .cursor/skills/verify-meetcrawl/bin/test_drive_pipeline.sh

check: tidy-check fmt hygiene vet staticcheck deadcode vulncheck secrets test test-race verify-drive-test
