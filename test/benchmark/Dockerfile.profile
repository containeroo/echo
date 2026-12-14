# syntax=docker/dockerfile:1.29

# Compile frontend assets on the native build platform.
FROM --platform=$BUILDPLATFORM node:26 AS frontend
WORKDIR /workspace/web
COPY web/package.json web/package-lock.json web/tsconfig.json ./
RUN --mount=type=cache,target=/root/.npm npm ci --include=dev
COPY web/src/ src/
RUN npm run build

# Build the benchmark-only Echo server with runtime profiling.
FROM golang:1.27 AS prep

ENV CGO_ENABLED=0

WORKDIR /workspace

# Copy the Go module manifests first so dependency downloads can be cached.
COPY go.mod go.sum ./

# Download modules before introducing build-specific arguments or source files.
# This keeps the dependency layer stable across normal source and version changes.
RUN --mount=type=cache,target=/go/pkg/mod \
  go mod download

ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
ARG LDFLAGS="-s -w -X main.Version=${VERSION}"

# Copy the Go source and templates.
COPY test/benchmark/profile/ test/benchmark/profile/
COPY test/benchmark/internal/profiling/ test/benchmark/internal/profiling/
COPY internal/ internal/
COPY pkg/ pkg/
COPY docs/openapi.go docs/openapi.yaml docs/
COPY templates/ templates/
COPY icons/ icons/
COPY web/templates/ web/templates/
COPY web/static/ web/static/
COPY --from=frontend /workspace/web/static/js/ web/static/js/
COPY web/web.go web/web.go

# Create writable runtime directories owned by the root group.
# The setgid bit keeps new files/directories in group 0, which supports
# OpenShift's arbitrary UID model while still running as a non-root user.
RUN install -d -o 0 -g 0 -m 2775 /outfs/config /outfs/data /outfs/tmp

# Build the binary.
# TARGETARCH defaults to the builder architecture for regular Docker builds,
# but can be set by buildx for cross-platform builds.
RUN --mount=type=cache,target=/go/pkg/mod \
  --mount=type=cache,target=/root/.cache/go-build \
  GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-$(go env GOARCH)} \
  go build \
  -ldflags="$LDFLAGS" \
  -o /outfs/echo \
  ./test/benchmark/profile

# Use distroless as a minimal base image for the Echo server binary.
# Refer to https://github.com/GoogleContainerTools/distroless for more details.
FROM gcr.io/distroless/static:nonroot

# Copy the binary and runtime directories while preserving directory permissions.
COPY --from=prep /outfs/ /

ENV HOME=/tmp \
  ECHO__LISTEN_ADDRESS=:8080 \
  ECHO__MANAGEMENT_LISTEN_ADDRESS=:8081

WORKDIR /work

# Run as a non-root user by default.
# Use GID 0 so the process can write to root-group-owned writable paths,
# which keeps the image compatible with OpenShift's arbitrary UID model.
USER 65532:0

ENTRYPOINT ["/echo"]
