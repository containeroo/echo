#!/bin/sh
# Run reliability tests with an isolated database unless one is supplied.
set -eu

if [ -z "${ECHO_TEST_DATABASE_URL:-}" ]; then
  # Allocate a unique container name so parallel invocations never share a database.
  workdir=$(mktemp -d "${TMPDIR:-/tmp}/echo-reliability.XXXXXXXX")
  container=${workdir##*/}

  # Remove the container and its anonymous PostgreSQL volume even after test failures.
  cleanup() {
    docker rm -fv "$container" >/dev/null 2>&1 || true
    rmdir "$workdir"
  }
  trap cleanup EXIT
  trap 'exit 129' HUP
  trap 'exit 130' INT
  trap 'exit 143' TERM

  printf 'Starting disposable PostgreSQL: %s\n' "$container"
  docker run --detach --rm \
    --name "$container" \
    --publish 127.0.0.1::5432 \
    --env POSTGRES_PASSWORD=test \
    postgres:19 >/dev/null

  # The image's temporary initialization server listens only on a Unix socket.
  # Wait for TCP readiness so tests cannot race database initialization.
  attempts=0
  until docker exec "$container" pg_isready -q -h 127.0.0.1 -U postgres -d postgres; do
    attempts=$((attempts + 1))
    if [ "$attempts" -ge 60 ]; then
      printf 'Disposable PostgreSQL did not become ready\n' >&2
      docker logs "$container" >&2 || true
      exit 1
    fi
    sleep 1
  done

  address=$(docker port "$container" 5432/tcp)
  port=${address##*:}
  export ECHO_TEST_DATABASE_URL="postgres://postgres:test@127.0.0.1:$port/postgres?sslmode=disable"
  printf 'PostgreSQL ready on 127.0.0.1:%s\n' "$port"
fi

if [ "${1:-}" = "--coverage" ]; then
  shift
  go test -coverpkg=./internal/...,./pkg/... -coverprofile=coverage.out -covermode=atomic -count=1 -parallel=4 -timeout=5m "$@"
  exit
fi

go test -race -count=1 -parallel=4 -timeout=5m \
  ./internal/app \
  ./internal/http/auth \
  ./internal/signal \
  ./internal/postgres \
  ./internal/notification
