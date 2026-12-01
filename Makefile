BIN := claudio
PREFIX ?= $(HOME)/.local
BINDIR := $(PREFIX)/bin

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -X main.version=$(VERSION)

# make try PR=12 [LEVEL=1|2|3]   run a PR's binary without touching the installed one
# make try PR=some/branch        same, for a branch on origin
# make try PR=local              same, for the current working tree
PR ?= local
LEVEL ?= 1

# make package [VERSION=1.2.3]   dist/ binaries, .deb and .rpm for amd64 and arm64
NFPM := go run github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.49.0
ARCHES := amd64 arm64
# Package managers reject a leading "v" and dashes in odd places; release
# tags are vX.Y.Z or vX.Y.Z-rc.N.
PKG_VERSION := $(patsubst v%,%,$(VERSION))

.PHONY: build install uninstall init clean test try sim smoke dist package

build:
	go build -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/claudio

try:
	@scripts/try.sh $(PR) $(LEVEL)

# make sim E=start|working|waiting|done|idle|stop|where   simulate a running session in the last `make try` sandbox
sim:
	@scripts/try-sim.sh $(E)

smoke: build
	@scripts/smoke.sh ./$(BIN)

install: build
	@mkdir -p $(BINDIR)
	@install -m 0755 $(BIN) $(BINDIR)/$(BIN)
	@echo "installed $(BINDIR)/$(BIN)"
	@case ":$$PATH:" in *":$(BINDIR):"*) ;; *) echo "warning: $(BINDIR) is not in PATH"; esac
	@$(BINDIR)/$(BIN) init

uninstall:
	@rm -f $(BINDIR)/$(BIN)
	@echo "removed $(BINDIR)/$(BIN) (config at $(HOME)/.config/claudio left untouched)"

init: build
	./$(BIN) init

dist:
	@mkdir -p dist
	@for arch in $(ARCHES); do \
		echo "build linux/$$arch $(VERSION)"; \
		CGO_ENABLED=0 GOOS=linux GOARCH=$$arch go build -trimpath -ldflags "-s -w $(LDFLAGS)" \
			-o dist/claudio-linux-$$arch ./cmd/claudio || exit 1; \
	done

package: dist
	@for arch in $(ARCHES); do \
		for fmt in deb rpm; do \
			sed -e "s|\$${GOARCH}|$$arch|g" -e "s|\$${VERSION}|$(PKG_VERSION)|g" packaging/nfpm.yaml > dist/nfpm-$$arch.yaml; \
			$(NFPM) pkg --config dist/nfpm-$$arch.yaml --packager $$fmt --target dist/ || exit 1; \
		done; \
	done
	@cd dist && sha256sum claudio-linux-* *.deb *.rpm > SHA256SUMS && cat SHA256SUMS

clean:
	@rm -f $(BIN)
	@rm -rf dist

test:
	go test ./...
