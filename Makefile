BINDIR ?= $(HOME)/.local/bin

.PHONY: build test smoke install uninstall

build:
	go build -trimpath -o op-reason .

test:
	go vet ./...
	go test -race ./...

smoke:
	./scripts/smoke.sh

install: build
	@set -eu; dir="$(BINDIR)"; mkdir -p "$$dir"; \
	for name in op op-reason-log; do \
		dest="$$dir/$$name"; \
		if [ -e "$$dest" ] || [ -L "$$dest" ]; then \
			[ "$$(readlink "$$dest")" = op-reason ] || { echo "Refusing to replace $$dest" >&2; exit 1; }; \
		fi; \
	done; \
	dest="$$dir/op-reason"; \
	if [ -e "$$dest" ] || [ -L "$$dest" ]; then \
		test ! -L "$$dest" && go version -m "$$dest" | grep -Eq '^[[:space:]]*path[[:space:]]+github.com/swiftyspiffy/op-reason$$' \
			|| { echo "Refusing to replace $$dest" >&2; exit 1; }; \
	fi; \
	tmp=$$(mktemp "$$dir/.op-reason.XXXXXX"); trap 'rm -f "$$tmp"' EXIT; \
	install -m 755 op-reason "$$tmp"; mv -T "$$tmp" "$$dest"; \
	for name in op op-reason-log; do \
		[ -L "$$dir/$$name" ] || ln -s op-reason "$$dir/$$name"; \
	done

uninstall:
	@set -eu; dir="$(BINDIR)"; \
	for name in op op-reason-log; do \
		if [ "$$(readlink "$$dir/$$name")" = op-reason ]; then rm "$$dir/$$name"; fi; \
	done; \
	if [ -f "$$dir/op-reason" ] && [ ! -L "$$dir/op-reason" ] && \
		go version -m "$$dir/op-reason" | grep -Eq '^[[:space:]]*path[[:space:]]+github.com/swiftyspiffy/op-reason$$'; then \
		rm "$$dir/op-reason"; \
	fi
