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

.PHONY: build install uninstall init clean test try smoke

build:
	go build -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/claudio

try:
	@scripts/try.sh $(PR) $(LEVEL)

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

clean:
	@rm -f $(BIN)

test:
	go test ./...
