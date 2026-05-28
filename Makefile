BIN := claudio
PREFIX ?= $(HOME)/.local
BINDIR := $(PREFIX)/bin

.PHONY: build install uninstall init clean test

build:
	go build -o $(BIN) ./cmd/claudio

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
