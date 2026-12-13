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

# Capture the source identity before either binary is built. Track the content of
# untracked files too, because Docker may include them in the build context.
source_fingerprint() {
  {
    git rev-parse HEAD
    git status --porcelain
    git diff HEAD --binary
    git ls-files --others --exclude-standard -z | xargs -0 shasum -a 256
  } | shasum -a 256
}
revision=$(git rev-parse HEAD)
if [ -n "$(git status --porcelain)" ]; then revision="$revision-dirty"; fi
source_before=$(source_fingerprint)

round_progress "Starting: $output"
build_images
if [ "$source_before" != "$(source_fingerprint)" ]; then
  printf 'Checkout changed while benchmark binaries were being built; rerun the benchmark
' >&2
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
