# syntax=docker/dockerfile:1.29
FROM --platform=$BUILDPLATFORM golang:1.27 AS build

WORKDIR /workspace

ARG TARGETOS
ARG TARGETARCH

COPY go.mod go.sum ./
COPY test/proxy/ test/proxy/

RUN --mount=type=cache,target=/root/.cache/go-build \
  CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-$(go env GOARCH)} \
  go build -ldflags='-s -w' -o /proxy ./test/proxy/cmd

FROM scratch
COPY --from=build /proxy /proxy
USER 65532:65532

ENTRYPOINT ["/proxy"]
