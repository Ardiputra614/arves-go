# Common tasks for working on ARVES GO itself. Apps made with `arves new`
# use the arves command instead.

.PHONY: all fmt vet test race bench docs check cli newapp

all: fmt vet test

fmt:
	gofmt -l -w .

vet:
	go vet ./...

test:
	go test ./...

# set REDIS_ADDR to also test Redis
race:
	go test -race ./...

# benchmarks are separate from the tests and never run in `make test`
bench:
	go test -run '^$$' -bench . -benchmem ./foundation ./middleware ./database ./realtime

docs:
	go run ./internal/docsgen

# what CI checks first: formatting, vet, tests with the race detector
check:
	test -z "$$(gofmt -l .)"
	go vet ./...
	go test -race ./...

cli:
	go build -o bin/arves ./cmd/arves

# make a new app with auth against this checkout, in a fresh temporary
# folder, and build it
newapp: cli
	dir=$$(mktemp -d) && cd $$dir && $(CURDIR)/bin/arves new toko --framework $(CURDIR) --no-tailwind && \
	cd toko && $(CURDIR)/bin/arves make:auth && go vet ./... && go build ./... && echo "built in $$dir/toko"
