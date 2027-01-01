BINARY := bin/swarm-gate
VERSION_FILE := internal/version/VERSION
VERSION := $(shell tr -d '[:space:]' < $(VERSION_FILE))
LDFLAGS := -s -w -X swarm-gate/internal/version.Version=$(VERSION)

.PHONY: build build-static build-linux-amd64 build-windows-amd64 test vet lint fmt fmt-check install-hooks bench bench-baseline bump-patch bump-minor bump-major clean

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

bump-patch:
	@python3 -c 'p=open("$(VERSION_FILE)").read().strip().split("."); p[2]=str(int(p[2])+1); v=".".join(p); open("$(VERSION_FILE)","w").write(v+"\n"); print("VERSION ->", v)'

bump-minor:
	@python3 -c 'p=open("$(VERSION_FILE)").read().strip().split("."); p[1]=str(int(p[1])+1); p[2]="0"; v=".".join(p); open("$(VERSION_FILE)","w").write(v+"\n"); print("VERSION ->", v)'

bump-major:
	@python3 -c 'p=open("$(VERSION_FILE)").read().strip().split("."); p[0]=str(int(p[0])+1); p[1]=p[2]="0"; v=".".join(p); open("$(VERSION_FILE)","w").write(v+"\n"); print("VERSION ->", v)'

clean:
	rm -rf bin dist
