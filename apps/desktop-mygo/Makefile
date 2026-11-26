# Every target runs through scripts/env.sh (Go 1.27.4, test temp folder, DRINGG_CORE_LIB).
# Run from apps/desktop-mygo. No target opens a window.
ENV := ./scripts/env.sh
# make test / check must not pass by skipping: a missing core library is a failure.
REQ := env DRINGG_REQUIRE_CORE=1

.PHONY: build vet test test-short test-cgo test-race check check-core core tidy cross modcheck generate check-no-web package-macos package-windows package-linux package-check
build: ; $(ENV) go build ./...
vet:   ; $(ENV) go vet ./...
# CGO_ENABLED=0 is the real target (Windows builds without a C toolchain); the dgcore create/destroy cycle
# test takes ~100 s because each core create+destroy takes ~1 s. test-short skips that test and the app's
# TestRealCoreLifecycle (the real engine created and destroyed twice, with TLS off); the token staleness test
# (go run ./gen, about a second) runs under -short too. No test reads the system trust store: the real engine of the
# app test is created with engine.TrustOff (internal/app/trust_guard_test.go enforces it).
test:  ; $(ENV) $(REQ) CGO_ENABLED=0 go test -count=1 -timeout 20m ./...
test-short: ; $(ENV) $(REQ) CGO_ENABLED=0 go test -short -count=1 -timeout 20m ./...
test-cgo:  ; $(ENV) $(REQ) CGO_ENABLED=1 go test -count=1 -timeout 20m ./...
test-race: ; $(ENV) $(REQ) CGO_ENABLED=1 go test -race -count=1 -timeout 20m ./...
core:  ; ./scripts/build-core.sh
# Regenerates internal/tokens/tokens_gen.go from design/ (a test fails when it is stale).
generate: ; $(ENV) go generate ./...
# No webview, Wails, JS or CSS in the app: the shell script (go list -deps on the four targets,
# file scan, text scan) and the alias-proof Go guard internal/noweb (go/parser + go/types over
# every file of the module: WebView, WindowOptions.URL/.Page, Window.Page().Load*, windows without
# Content, web plugins, ...). Both must pass.
check-no-web:
	./scripts/check-no-web.sh
	$(ENV) go test -count=1 ./internal/noweb/
# The library is never built silently: check tells you to run `make core`.
check-core:
	@$(ENV) sh -c 'if [ ! -f "$$DRINGG_CORE_LIB" ]; then echo "make check: core library not found at $$DRINGG_CORE_LIB" >&2; echo "run: make core   (builds libdringg from the repository core), or set DRINGG_CORE_LIB" >&2; exit 1; fi; echo "core library: $$DRINGG_CORE_LIB"'
# Online on purpose: this is the one target allowed to reach the module proxy.
tidy:  ; DRINGG_GO_ONLINE=1 $(ENV) go mod tidy
# Offline module checks. `go mod tidy -diff` needs every module (also those of test dependencies)
# in the module cache; if it cannot run offline it fails here and `make tidy` (online) is the fix.
modcheck:
	$(ENV) go mod verify
	$(ENV) go mod tidy -diff
# Compile-only checks from the Mac: nothing here is executed on Windows or Linux.
# Per target: build, go vet, and compile (not run) every test binary.
CROSS := windows/amd64 windows/arm64 linux/amd64 linux/arm64
cross:
	@set -e; for t in $(CROSS); do os=$${t%/*}; arch=$${t#*/}; \
	  echo "== $$os/$$arch: build, vet, test -c"; \
	  $(ENV) env GOOS=$$os GOARCH=$$arch CGO_ENABLED=0 go build ./...; \
	  $(ENV) env GOOS=$$os GOARCH=$$arch CGO_ENABLED=0 go vet ./...; \
	  for p in $$($(ENV) go list ./...); do \
	    $(ENV) env GOOS=$$os GOARCH=$$arch CGO_ENABLED=0 go test -c -o .local/cross-test.bin $$p; \
	  done; \
	done
# Development packages into ../../build/desktop-mygo/dist (docs/packaging.md). Ad hoc signature only; nothing is
# launched, installed, notarized or uploaded. package-macos: arm64 (ARCH=amd64 needs an x86_64 core, not built yet).
# package-windows / package-linux need the core library of each architecture as input (DRINGG_CORE_DLL_AMD64,
# DRINGG_CORE_SO_AMD64, ...); without it they build the executable and stop with status 3 and a message.
ARCH ?= arm64
package-macos:   ; ./scripts/package-macos.sh $(ARCH)
package-windows: ; ./scripts/package-windows.sh $(WINARCH)
package-linux:   ; ./scripts/package-linux.sh $(LINUXARCH)
package-check:   ; ./scripts/package-check.sh
check: check-core build vet modcheck check-no-web test cross
