# make check runs every check that a commit needs. make nak plays the
# calls of bean's delivery client against the program on loopback (needs
# nak and curl). make guards takes each guard out and sees its test fail.
PY ?= python3
DOCS = README.md docs/PEER.md docs/DECISIONS.md

.PHONY: check fmt vet test prose build nak guards

check: fmt vet test prose

fmt:
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "gofmt:"; echo "$$out"; exit 1; fi
	go mod tidy -diff

vet:
	go vet ./...

test:
	go test -race -count=1 ./...

prose:
	$(PY) -I tools/checkprose.py $(DOCS)

build:
	CGO_ENABLED=0 go build -trimpath -o bean-delivery-host .

nak:
	tools/nak.sh

guards:
	$(PY) -I tools/guards.py
