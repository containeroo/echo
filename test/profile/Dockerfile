# syntax=docker/dockerfile:1.29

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

# Keep source and version changes out of the dependency layer.
COPY go.mod go.sum ./

RUN --mount=type=cache,target=/go/pkg/mod \
  go mod download

ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
ARG LDFLAGS="-s -w -X main.Version=${VERSION}"

COPY test/profile/ test/profile/
COPY test/internal/profile/ test/internal/profile/
COPY internal/ internal/
COPY pkg/ pkg/
COPY docs/openapi.go docs/openapi.yaml docs/
COPY templates/ templates/
COPY icons/ icons/
COPY web/templates/ web/templates/
COPY web/static/ web/static/
COPY --from=frontend /workspace/web/static/js/ web/static/js/
COPY web/web.go web/web.go

# OpenShift can assign any UID. Setgid keeps new files in group 0.
RUN install -d -o 0 -g 0 -m 2775 /outfs/config /outfs/data /outfs/tmp

# Fall back to the builder architecture when buildx omits TARGETARCH.
RUN --mount=type=cache,target=/go/pkg/mod \
  --mount=type=cache,target=/root/.cache/go-build \
  GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-$(go env GOARCH)} \
  go build \
  -ldflags="$LDFLAGS" \
  -o /outfs/echo \
  ./test/profile/cmd

FROM gcr.io/distroless/static:nonroot

COPY --from=prep /outfs/ /

ENV HOME=/tmp \
  ECHO__LISTEN_ADDRESS=:8080 \
  ECHO__INGESTION_LISTEN_ADDRESS=:8082 \
  ECHO__MANAGEMENT_LISTEN_ADDRESS=:8081

WORKDIR /work

# Group 0 grants write access to the runtime directories.
USER 65532:0

ENTRYPOINT ["/echo"]
