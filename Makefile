# creampi — run via mise so Go 1.27 is used: `mise exec -- make check`
GO ?= go
BIN := bin/creampi
VERSION ?= 0.1.0-dev
LDFLAGS := -X main.version=$(VERSION)

.PHONY: build test vet check install fmt hooks changelog dist pack-lock

build:
	$(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/creampi

vet:
	$(GO) vet ./...

test:
	$(GO) test ./...

fmt:
	@test -z "$$(gofmt -l .)" || (gofmt -l . ; echo "gofmt needed"; exit 1)

# check = formatting + vet + unit tests + golden tests. Tests that start Pi use
# the hermetic harness (internal/harness) and never touch the real profile.
check: fmt vet test

install: build
	install -Dm755 $(BIN) $(HOME)/.local/bin/creampi

# hooks = make git run scripts/hooks (a push without a CHANGELOG.md update is refused).
hooks:
	git config core.hooksPath scripts/hooks
	@echo "git hooks installed: pushes must update CHANGELOG.md"

# changelog = what the pre-push hook checks, for what is not pushed yet.
changelog:
	scripts/check-changelog.sh "$$(git rev-parse origin/main)" HEAD

# dist = release archives for Linux and macOS in dist/ (make dist VERSION=0.1.0).
dist:
	scripts/dist.sh $(VERSION)

# pack-lock = write the lock file of the extensions creampi brings again, after a version changed in
# internal/pack/files/pack.json (needs npm; downloads no package).
pack-lock:
	scripts/pack-lock.sh
