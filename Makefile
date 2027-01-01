# make check runs every check that a commit needs. make nak plays the
# calls of bean's delivery client against the program on loopback (needs
# nak and curl). make guards takes each guard out and sees its test fail.
# make cross runs trial 1's send and receive against bean-deliver, through
# the program on loopback (needs nak, curl and bean's run.sh). make accept
# installs a release of bean, and runs item 6 of the acceptance test of
# bean-packs (needs the network for that install).
PY ?= python3
CLIENT = cmd/bean-deliver
PACKS = cmd/bean-packs
DOCS = README.md docs/OPEN-HOST.md docs/PEER.md docs/DECISIONS.md docs/ROADMAP.md $(CLIENT)/README.md $(PACKS)/README.md \
	$(wildcard docs/plans/*.md)

.PHONY: check fmt vet lines test client same prose build nak guards cross accept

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
	go vet -tags cross ./...

test:
	go test -race -count=1 ./...

# The client and bean-packs are modules of their own, which the steps
# above do not see (DECISIONS 16 and 22). The client's test of the path
# builds the host, and runs it on loopback.
client:
	cd $(CLIENT) && go vet ./...
	cd $(CLIENT) && go vet -tags cross ./...
	cd $(CLIENT) && go test -race -count=1 ./...
	cd $(CLIENT) && go mod tidy -diff
	@if command -v govulncheck >/dev/null; then cd $(CLIENT) && govulncheck ./...; else echo "govulncheck is not installed: the client's scan is skipped"; fi
	cd $(PACKS) && go vet ./...
	cd $(PACKS) && go vet -tags accept ./...
	cd $(PACKS) && go test -race -count=1 ./...
	cd $(PACKS) && go mod tidy -diff
	@if command -v govulncheck >/dev/null; then cd $(PACKS) && govulncheck ./...; else echo "govulncheck is not installed: the scan of bean-packs is skipped"; fi

# go-nostr and coder/websocket stand at one version in the three go.mod
# files.
same:
	@for m in github.com/nbd-wtf/go-nostr github.com/coder/websocket; do \
	  a=$$(awk -v m=$$m '$$1 == m { print $$2 }' go.mod); \
	  for d in $(CLIENT) $(PACKS); do \
	    b=$$(awk -v m=$$m '$$1 == m { print $$2 }' $$d/go.mod); \
	    [ -n "$$a" ] && [ "$$a" = "$$b" ] || { echo "$$m: $$a at the root, $$b in $$d"; exit 1; }; \
	  done; \
	  echo "$$m: $$a in all three"; \
	done

prose:
	$(PY) -I tools/checkprose.py $(DOCS)

build:
	CGO_ENABLED=0 go build -trimpath -o bean-courier .

nak:
	tools/nak.sh

guards:
	$(PY) -I tools/guards.py $(PART)

# The cross test with trial 1 (DECISIONS 18). It is not in CI: it needs
# nak, and bean beside this repository, or BEAN_RUN. Set BEAN to the
# absolute path of a hybrid bean binary to exercise a real share and reply.
BEAN_RUN ?= $(CURDIR)/../bean/examples/delivery/run.sh
cross:
	go test -tags cross -count=1 -run '^TestOpenPeer$$' -v .
	cd $(CLIENT) && BEAN_RUN="$(BEAN_RUN)" go test -tags cross -count=1 -run '^Test(Cross|HybridExchange)$$' -v .

# Item 6 of the acceptance test of bean-packs (DECISIONS 22). It installs
# this release of bean into a scratch folder, and runs the test there.
# The test takes BEAN_DIR out of bean's environment, and gives bean a
# scratch -dir. The name moves to 0.9 at that release.
BEAN_RELEASE = v0.9.0
accept:
	@d=$$(mktemp -d) && trap 'rm -rf "$$d"' EXIT && \
	GOBIN=$$d go install github.com/Conscious-Repository/bean/cmd/bean@$(BEAN_RELEASE) && \
	"$$d/bean" version && \
	cd $(PACKS) && BEAN=$$d/bean go test -tags accept -count=1 -run '^TestAccept6OfflineComparison$$' -v . && \
	cd $(CURDIR) && BEAN=$$d/bean $(PY) -I tools/guards.py A6
