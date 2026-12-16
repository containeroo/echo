# syntax=docker/dockerfile:1.29
FROM --platform=$BUILDPLATFORM golang:1.27 AS build

WORKDIR /workspace

ARG TARGETOS
ARG TARGETARCH

COPY go.mod go.sum ./
COPY internal/ internal/
COPY pkg/ pkg/
COPY icons/ icons/
COPY test/benchmark/cmd/ test/benchmark/cmd/
COPY test/benchmark/internal/ test/benchmark/internal/
COPY test/internal/docker/ test/internal/docker/
COPY test/internal/profile/protocol/ test/internal/profile/protocol/

RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
  CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-$(go env GOARCH)} \
  go build -ldflags='-s -w' -o /echo-benchmark ./test/benchmark/cmd/runner

FROM scratch

COPY --from=build /echo-benchmark /echo-benchmark

USER 65532:65532

ENTRYPOINT ["/echo-benchmark"]
CMD ["load"]
