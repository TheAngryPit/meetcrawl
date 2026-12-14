.DEFAULT_GOAL := help

STATICCHECK := honnef.co/go/tools/cmd/staticcheck@v0.8.2
GOVULNCHECK := golang.org/x/vuln/cmd/govulncheck@v1.10.0
GITLEAKS := github.com/zricethezav/gitleaks/v8@v8.30.1
DEADCODE := golang.org/x/tools/cmd/deadcode@v0.53.0

.PHONY: help test test-race vet staticcheck deadcode vulncheck secrets tidy tidy-check fmt hygiene verify-drive-test release-check check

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
		'  release-check Check all four archives and test privacy on the packaged host binary.' \
		'  check       Run tidy, fmt, hygiene, vet, staticcheck, deadcode, vulncheck, secrets, unit tests, race tests and release-check (GOWORK=off).'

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

release-check:
	@set -e; \
	dir="$$(mktemp -d)"; \
	trap 'rm -rf "$$dir"' EXIT; \
	mkdir "$$dir/used"; touch "$$dir/used/.keep"; \
	code=0; bash scripts/release.sh 0.0.0-check "$$dir/used" >/dev/null 2>&1 || code=$$?; \
	if [ "$$code" -ne 2 ] || [ ! -f "$$dir/used/.keep" ]; then echo "release must refuse a nonempty output directory"; exit 1; fi; \
	mkdir "$$dir/empty"; ln -s "$$dir/empty" "$$dir/link"; \
	for path in "$$dir/link" "$$dir/link/"; do \
		code=0; bash scripts/release.sh 0.0.0-check "$$path" >/dev/null 2>&1 || code=$$?; \
		if [ "$$code" -ne 2 ] || [ -n "$$(ls -A "$$dir/empty")" ]; then echo "release must refuse a symlink output directory"; exit 1; fi; \
	done; \
	bash scripts/release.sh 0.0.0-check "$$dir/dist" >/dev/null; \
	python3 scripts/check_release.py "$$dir/dist" 0.0.0-check; \
	(cd "$$dir/dist" && shasum -a 256 -c checksums.txt); \
	host="meetcrawl_0.0.0-check_$$(go env GOOS)_$$(go env GOARCH)"; \
	if [ -f "$$dir/dist/$$host.tar.gz" ]; then \
		tar -xzf "$$dir/dist/$$host.tar.gz" -C "$$dir" "$$host/meetcrawl"; \
		REPO_ROOT="$$(pwd)" MEETCRAWL_BIN="$$dir/$$host/meetcrawl" bash .cursor/skills/verify-meetcrawl/bin/probe_privacy.sh "$$dir/privacy"; \
	fi

check: tidy-check fmt hygiene vet staticcheck deadcode vulncheck secrets test test-race verify-drive-test release-check
