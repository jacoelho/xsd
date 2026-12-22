.SUFFIXES:
MAKEFLAGS+=-r -R

BIN := $(CURDIR)/bin
STATICCHECK_VERSION := v0.8.2
GOLANGCI_LINT_VERSION := v2.15.0
ZIZMOR_VERSION := 1.33.1
BENCHSTAT_VERSION := v0.0.0-20260112171951-5abaabe9f1bd
export GOBIN := $(BIN)

.PHONY: test
test:
	go test ./...

# Only linux hosts execute 386 binaries (darwin dropped 386 in Go 1.15), so other
# hosts vet the linux/386 build instead of running it.
.PHONY: test-32bit
test-32bit:
ifeq ($(shell go env GOHOSTOS),linux)
	GOARCH=386 CGO_ENABLED=0 go test ./...
else
	@echo "test-32bit: host is not linux, vetting linux/386 instead of running its tests"
	GOOS=linux GOARCH=386 go vet ./...
endif

.PHONY: race
race:
	go test -race -timeout=20m ./...

# The one package with files that only the js/wasm build compiles.
JS_WASM_PACKAGE := ./cmd/wasmxsd

.PHONY: wasm-test
wasm-test:
	GOOS=js GOARCH=wasm go test -exec="$$(go env GOROOT)/lib/wasm/go_js_wasm_exec" . ./xsderrors $(JS_WASM_PACKAGE)

.PHONY: fuzz-smoke
fuzz-smoke:
	go test -run '^$$' -fuzz='^FuzzReader$$' -fuzztime=10s ./pkg/xmlstream
	go test -run '^$$' -fuzz='^FuzzReaderClosingTag$$' -fuzztime=10s ./pkg/xmlstream
	go test -run '^$$' -fuzz='^FuzzFormatRoundTrip$$' -fuzztime=10s ./internal/format
	go test -run '^$$' -fuzz='^FuzzSchemaParserLimits$$' -fuzztime=10s ./internal/schema
	go test -run '^$$' -fuzz='^FuzzValidateNeverPanics$$' -fuzztime=10s ./internal/validate
	go test -run '^$$' -fuzz='^FuzzResolveFromAdmittedReferences$$' -fuzztime=10s ./internal/source
	go test -run '^$$' -fuzz='^FuzzACompositionAllocatesInProportionToItsCharge$$' -fuzztime=10s ./internal/source
	go test -run '^$$' -fuzz='^FuzzReferencePartsRoundTrip$$' -fuzztime=10s ./internal/uriref
	go test -run '^$$' -fuzz='^FuzzCheckAgreesWithParse$$' -fuzztime=10s ./internal/uriref
	go test -run '^$$' -fuzz='^FuzzReferenceOperationsReturnParsedReferences$$' -fuzztime=10s ./internal/uriref
	go test -run '^$$' -fuzz='^FuzzResolveKeepsInheritedComponents$$' -fuzztime=10s ./internal/uriref
	go test -run '^$$' -fuzz='^FuzzResolveAdmittedFailsOnlyOpaqueBase$$' -fuzztime=10s ./internal/uriref
	go test -run '^$$' -fuzz='^FuzzXSDRegexSyntax$$' -fuzztime=10s ./internal/xsdregex
	go test -run '^$$' -fuzz='^FuzzDFAMatchesFallback$$' -fuzztime=10s ./internal/xsdregex

.PHONY: bench
bench:
	go test -run '^$$' -bench=. -benchmem ./...

.PHONY: bench-smoke
bench-smoke:
	go test -run '^$$' -bench=. -benchtime=2x -benchmem ./...

LIBXML2 ?= /usr/bin/xmllint
LARGE_RUNS ?= 10

.PHONY: bench-libxml2
bench-libxml2: xmllint
	$(LIBXML2) --version
	XSD_LARGE_BENCHMARK=1 XSD_LARGE_RUNS=$(LARGE_RUNS) XSD_LARGE_LIBXML2=$(LIBXML2) \
		go test ./tests -run '^TestLargeXMLLintBenchmark$$' -timeout=90m -count=1 -v

.PHONY: benchstat
benchstat: $(BIN)/benchstat

$(BIN)/benchstat: go.mod Makefile | $(BIN)
	go install golang.org/x/perf/cmd/benchstat@$(BENCHSTAT_VERSION)

.PHONY: xmllint
xmllint: | $(BIN)
	go build -o $(BIN)/xmllint ./cmd/xmllint

.PHONY: wasm
wasm:
	GOOS=js GOARCH=wasm go build -ldflags="-s -w" -o web/xsd.wasm ./cmd/wasmxsd
	cp $$(go env GOROOT)/lib/wasm/wasm_exec.js web/wasm_exec.js

.PHONY: web
web: wasm
	go run ./cmd/xsdweb

.PHONY: site
site: wasm | $(BIN)
	tmp=$$(mktemp -d "$(BIN)/site.XXXXXX") && trap 'rm -rf "$$tmp"' EXIT && \
	go run ./cmd/xsdweb -publish "$$tmp/site" && \
	rm -rf "$(BIN)/site" && mv "$$tmp/site" "$(BIN)/site"

.PHONY: web-test
web-test:
	node --test web/js/*.test.js

.PHONY: browser-test
browser-test:
	npm --prefix web/js run test:browser

ORACLE_JOBS ?= 6
ORACLE_CASES ?=
ORACLE_AGAIN ?=

.PHONY: oracle-measure
oracle-measure:
	go run ./tools/oracles/measure -j $(ORACLE_JOBS) $(if $(ORACLE_AGAIN),-again) $(ORACLE_CASES)

.PHONY: staticcheck
staticcheck: $(BIN)/staticcheck
	$(BIN)/staticcheck ./...

$(BIN)/staticcheck: go.mod Makefile | $(BIN)
	go install honnef.co/go/tools/cmd/staticcheck@$(STATICCHECK_VERSION)


.PHONY: lint-config
lint-config: $(BIN)/golangci-lint
	$(BIN)/golangci-lint config verify

# The host pass cannot see the js/wasm files of $(JS_WASM_PACKAGE), source or
# tests, so the linter policy also runs on that build of the package.
.PHONY: lint
lint: lint-config lint-workflows lint-test-only-code
	$(BIN)/golangci-lint run
	GOOS=js GOARCH=wasm $(BIN)/golangci-lint run $(JS_WASM_PACKAGE)/...

# Unexported production code reached only by tests is unused once tests are
# excluded. The host build cannot see the js/wasm callers of
# $(JS_WASM_PACKAGE), so that package is checked by the js/wasm pass.
.PHONY: lint-test-only-code
lint-test-only-code: $(BIN)/golangci-lint
	$(BIN)/golangci-lint run --tests=false --enable-only unused $(shell go list -f '{{.Dir}}' ./... | grep -v '$(JS_WASM_PACKAGE:.%=%)$$' | sed 's|^$(CURDIR)|.|')
	GOOS=js GOARCH=wasm $(BIN)/golangci-lint run --tests=false --enable-only unused ./...

.PHONY: lint-workflows
lint-workflows:
	uvx zizmor@$(ZIZMOR_VERSION) --offline .github/workflows

$(BIN)/golangci-lint: go.mod .golangci.yml Makefile | $(BIN)
	go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)

$(BIN):
	mkdir -p $@
