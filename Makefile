BINARY := bin/swarm-gate
VERSION ?= 0.2.0
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: build build-static build-linux-amd64 build-windows-amd64 test vet lint install-hooks bench bench-baseline clean

build:
	go build -ldflags "$(LDFLAGS)" -o $(BINARY) ./cmd/swarm-gate

build-static:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS) -extldflags '-static'" -o $(BINARY) ./cmd/swarm-gate

build-linux-amd64:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/swarm-gate-linux-amd64 ./cmd/swarm-gate

build-windows-amd64:
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/swarm-gate-windows-amd64.exe ./cmd/swarm-gate

test:
	go test -race -count=1 ./...

vet:
	go vet ./...

lint:
	@unfmt=$$(gofmt -l .); if [ -n "$$unfmt" ]; then echo "gofmt needed:"; echo "$$unfmt"; exit 1; fi
	go vet ./...
	@if command -v golangci-lint >/dev/null 2>&1; then golangci-lint run; else echo "golangci-lint not installed; skipped"; fi

install-hooks:
	git config core.hooksPath .githooks
	chmod +x .githooks/pre-commit

bench:
	go test -bench=. -benchmem ./internal/bench/...

bench-baseline:
	SWARM_GATE_UPDATE_BASELINE=1 go test -count=1 -run TestGenerateBaselineReport ./internal/bench/...

clean:
	rm -rf bin dist
