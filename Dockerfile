# syntax=docker/dockerfile:1

FROM golang:1.24-alpine AS builder
WORKDIR /src

# Zero external dependencies in root go.mod.
COPY go.mod ./
COPY cmd/ ./cmd/
COPY internal/ ./internal/

ARG TARGETOS=linux
ARG TARGETARCH=amd64
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o /out/swarm-gate ./cmd/swarm-gate

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=builder /out/swarm-gate /swarm-gate

# Match Kubernetes securityContext (UID/GID 65532, non-root, read-only rootfs).
USER 65532:65532
EXPOSE 8080

ENTRYPOINT ["/swarm-gate"]
