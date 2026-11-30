# make check runs every check that a commit needs. make nak plays the
# calls of bean's delivery client against the program on loopback (needs
# nak and curl). make guards takes each guard out and sees its test fail.
# make cross runs trial 1's send and receive against bean-deliver, through
# the program on loopback (needs nak, curl and bean's run.sh).
PY ?= python3
CLIENT = cmd/bean-deliver
DOCS = README.md docs/PEER.md docs/DECISIONS.md $(CLIENT)/README.md

.PHONY: check fmt vet lines test client same prose build nak guards cross

check: fmt vet lines test client same prose

# The relay and the file store stay small: at most 560 lines with no
# blank line and no comment (DECISIONS 3 and 14).
lines:
	@n=$$(cat relay.go store.go | grep -v '^[[:space:]]*$$' | grep -v '^[[:space:]]*//' | wc -l | tr -d ' '); echo "relay.go and store.go: $$n lines"; [ $$n -le 560 ] || { echo "past 560: ask the owner"; exit 1; }

fmt:
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "gofmt:"; echo "$$out"; exit 1; fi
	go mod tidy -diff

vet:
	go vet ./...

test:
	go test -race -count=1 ./...

# The client is a module of its own, which the steps above do not see
# (DECISIONS 16). Its test of the path builds the host, and runs it on
# loopback.
client:
	cd $(CLIENT) && go vet ./...
	cd $(CLIENT) && go vet -tags cross ./...
	cd $(CLIENT) && go test -race -count=1 ./...
	cd $(CLIENT) && go mod tidy -diff
	@if command -v govulncheck >/dev/null; then cd $(CLIENT) && govulncheck ./...; else echo "govulncheck is not installed: the client's scan is skipped"; fi

# go-nostr and coder/websocket stand at one version in both go.mod files.
same:
	@for m in github.com/nbd-wtf/go-nostr github.com/coder/websocket; do \
	  a=$$(awk -v m=$$m '$$1 == m { print $$2 }' go.mod); \
	  b=$$(awk -v m=$$m '$$1 == m { print $$2 }' $(CLIENT)/go.mod); \
	  [ -n "$$a" ] && [ "$$a" = "$$b" ] || { echo "$$m: $$a at the root, $$b in the client"; exit 1; }; \
	  echo "$$m: $$a in both"; \
	done

prose:
	$(PY) -I tools/checkprose.py $(DOCS)

build:
	CGO_ENABLED=0 go build -trimpath -o bean-courier .

nak:
	tools/nak.sh

guards:
	$(PY) -I tools/guards.py

# The cross test with trial 1 (DECISIONS 18). It is not in CI: it needs
# nak, and bean beside this repository, or BEAN_RUN.
BEAN_RUN ?= $(CURDIR)/../bean/examples/delivery/run.sh
cross:
	cd $(CLIENT) && BEAN_RUN=$(BEAN_RUN) go test -tags cross -count=1 -run '^TestCross$$' -v .
