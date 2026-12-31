BINARY := bin/mcp-gate
VERSION_FILE := internal/version/VERSION
VERSION := $(shell tr -d '[:space:]' < $(VERSION_FILE))
LDFLAGS := -s -w -X mcp-gate/internal/version.Version=$(VERSION)

.PHONY: build build-static build-linux-amd64 build-windows-amd64 test vet lint fmt fmt-check bench bench-baseline bump-patch bump-minor bump-major clean

build:
	go build -ldflags "$(LDFLAGS)" -o $(BINARY) ./cmd/mcp-gate

build-static:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS) -extldflags '-static'" -o $(BINARY) ./cmd/mcp-gate

build-linux-amd64:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/mcp-gate-linux-amd64 ./cmd/mcp-gate

build-windows-amd64:
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/mcp-gate-windows-amd64.exe ./cmd/mcp-gate

test:
	go test -race -count=1 ./...

vet:
	go vet ./...

lint:
	golangci-lint run ./...

fmt:
	golangci-lint fmt ./...

fmt-check:
	@diff=$$(golangci-lint fmt --diff ./...); if [ -n "$$diff" ]; then echo "$$diff"; exit 1; fi

bench:
	go test -bench=. -benchmem ./internal/bench/...

bench-baseline:
	MCP_GATE_UPDATE_BASELINE=1 go test -count=1 -run TestGenerateBaselineReport ./internal/bench/...

bump-patch:
	@python3 -c 'p=open("$(VERSION_FILE)").read().strip().split("."); p[2]=str(int(p[2])+1); v=".".join(p); open("$(VERSION_FILE)","w").write(v+"\n"); print("VERSION ->", v)'

bump-minor:
	@python3 -c 'p=open("$(VERSION_FILE)").read().strip().split("."); p[1]=str(int(p[1])+1); p[2]="0"; v=".".join(p); open("$(VERSION_FILE)","w").write(v+"\n"); print("VERSION ->", v)'

bump-major:
	@python3 -c 'p=open("$(VERSION_FILE)").read().strip().split("."); p[0]=str(int(p[0])+1); p[1]=p[2]="0"; v=".".join(p); open("$(VERSION_FILE)","w").write(v+"\n"); print("VERSION ->", v)'

clean:
	rm -rf bin dist
