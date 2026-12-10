GO       ?= go
SCENARIO ?= all

.PHONY: all run demo pipeline recovery test race vet fmt bench clean

all: fmt vet test

run: demo

demo:
	$(GO) run ./examples/demo -scenario $(SCENARIO)

pipeline:
	$(GO) run ./examples/demo -scenario pipeline

recovery:
	$(GO) run ./examples/demo -scenario recovery

test:
	$(GO) test ./... -count=1 -timeout 120s

race:
	$(GO) test -race ./... -count=1 -timeout 300s

vet:
	$(GO) vet ./...

fmt:
	gofmt -l -w .

bench:
	$(GO) test -run '^$$' -bench . -benchmem

clean:
	$(GO) clean -testcache
