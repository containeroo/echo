#!/bin/sh
# Measure HTTP ping throughput using a fresh Echo image and disposable PostgreSQL database.
set -eu

# The benchmark runs from the repository root; locate sourced files relative to this script.
benchmark_dir=$(CDPATH= cd "$(dirname "$0")" && pwd)
. "$benchmark_dir/scripts/config.sh"
. "$benchmark_dir/scripts/stack.sh"
. "$benchmark_dir/scripts/fixture.sh"
. "$benchmark_dir/scripts/measurement.sh"

# Keep suite progress separate from measurement output and quiet for standalone runs.
round_progress() {
  if [ -n "$round" ]; then
    printf '[Round %s] %s\n' "$round" "$1"
  fi
}

validate_config

# Retention is opt-in; normal throughput runs do not include cleanup.
maintenance_interval=8760h
if [ "$ping_history_limit" -gt 0 ]; then maintenance_interval=1m; fi

mkdir -p "$results_dir"
workdir=$(mktemp -d "${TMPDIR:-/tmp}/echo-benchmark.XXXXXXXX")
name=${workdir##*/}
output=${output:-$name.json}
postgres="$name-postgres"
apps=""
image="echo-benchmark:$name"
client_image="echo-benchmark-client:$name"
client_container="$name-client"

profile_token=""
profile_url=""

trap cleanup EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM

# Capture checkout state separately so a failed integrity check identifies the changed component.
capture_source_state() {
  mkdir -p "$1" || return 1
  git rev-parse HEAD > "$1/revision" || return 1
  git status --porcelain --untracked-files=all > "$1/status" || return 1
  git diff HEAD --binary --no-ext-diff --no-textconv --no-color > "$1/tracked-diff" || return 1
  git ls-files --others --exclude-standard -z > "$1/untracked-paths" || return 1
  # Avoid invoking shasum without file arguments when the checkout has no untracked files.
  : > "$1/untracked-content" || return 1
  if [ -s "$1/untracked-paths" ]; then
    xargs -0 shasum -a 256 -- < "$1/untracked-paths" > "$1/untracked-content" || return 1
  fi
}

# Report changed components without printing potentially sensitive source contents.
source_state_matches() {
  changed=false
  for component in revision status tracked-diff untracked-paths untracked-content; do
    if ! cmp -s "$1/$component" "$2/$component"; then
      printf '  Changed checkout component: %s\n' "$component" >&2
      changed=true
    fi
  done
  [ "$changed" = false ]
}

if ! capture_source_state "$workdir/source-before"; then
  printf 'Unable to capture checkout state before building benchmark binaries\n' >&2
  exit 1
fi
revision=$(cat "$workdir/source-before/revision")
if [ -s "$workdir/source-before/status" ]; then revision="$revision-dirty"; fi

round_progress "Starting: $output"
build_images
if ! capture_source_state "$workdir/source-after"; then
  printf 'Unable to capture checkout state after building benchmark binaries\n' >&2
  exit 1
fi
if ! source_state_matches "$workdir/source-before" "$workdir/source-after"; then
  printf 'Checkout changed while benchmark binaries were being built; rerun the benchmark\n' >&2
  exit 1
fi
round_progress "Starting PostgreSQL and Echo"
start_postgres
create_diagnostics_extension
start_replicas
round_progress "Preparing benchmark fixture"
configure_event_age_index
seed_signals
seed_history
seed_outage_signals
wait_for_leader
round_progress "Running: $output (warmup $warmup, measurement $duration)"
run_benchmark
