#!/bin/sh
# Disposable Docker stack lifecycle and cleanup.
# Sourced by run.sh; do not execute directly.

# Keep benchmark data, containers, images and network separate from make run.
cleanup() {
  status=$?
  trap - EXIT
  postgres_exists=false
  if docker container inspect "$postgres" >/dev/null 2>&1; then
    postgres_exists=true
  fi
  if [ "$status" -ne 0 ]; then
    for app in $apps; do docker logs --tail 40 "$app" >&2 || true; done
    if [ "$postgres_exists" = true ]; then
      docker logs --tail 20 "$postgres" >&2 || true
    fi
  fi
  if [ "$client_location" = docker ]; then
    docker rm -fv "$client_container" >/dev/null 2>&1 || true
    docker image rm "$client_image" >/dev/null 2>&1 || true
  fi
  for app in $apps; do docker rm -fv "$app" >/dev/null 2>&1 || true; done
  if [ "$explain" = true ] && [ "$postgres_exists" = true ]; then
    # Preserve sampled execution plans even when a diagnostic run fails.
    if docker logs --timestamps "$postgres" > "$workdir/postgres.log" 2>&1 &&
      mv "$workdir/postgres.log" "$results_dir/$output.postgres.log"; then
      printf '\nPostgreSQL execution plans: %s\n' "$results_dir/$output.postgres.log"
    else
      printf 'Unable to collect PostgreSQL execution plans\n' >&2
      if [ "$status" -eq 0 ]; then status=1; fi
    fi
  fi
  if [ "$status" -eq 0 ] && [ "$keep_database" = true ]; then
    # Leave only the database running for offline query-plan inspection.
    docker network disconnect "$name" "$postgres" >/dev/null 2>&1 || true
    printf '\nRetained benchmark database: %s\n' "$postgres"
    printf 'Inspect: docker exec -it %s psql -X -U postgres -d postgres\n' "$postgres"
    printf 'Cleanup: docker rm -fv %s\n' "$postgres"
  else
    docker rm -fv "$postgres" >/dev/null 2>&1 || true
  fi
  docker network rm "$name" >/dev/null 2>&1 || true
  docker image rm "$image" >/dev/null 2>&1 || true
  rm -rf "$workdir"
  if [ "$status" -eq 0 ]; then
    round_progress "Completed: $output"
  else
    round_progress "Failed (exit $status): $output" >&2
  fi
  exit "$status"
}

# Build the load generator and the isolated application image.
build_images() {
  printf 'Building benchmark client and current Echo source\n'
  go build -o "$workdir/echo-benchmark" ./test/benchmark/cmd
  if [ "$profile_mode" = off ]; then
    docker build --tag "$image" .
  else
    docker build --file test/profile/Dockerfile --tag "$image" .
    profile_token=$(openssl rand -hex 32)
  fi
  if [ "$client_location" = docker ]; then
    docker build --file test/benchmark/Dockerfile --tag "$client_image" .
  fi
  docker network create "$name" >/dev/null
}

# Start PostgreSQL with optional diagnostics and wait for readiness.
start_postgres() {
  # Only permit explicit, durability-preserving tuning settings in the disposable database.
  set --
  if [ -n "$wal_compression" ]; then set -- "$@" -c "wal_compression=$wal_compression"; fi
  if [ -n "$max_wal_size" ]; then set -- "$@" -c "max_wal_size=$max_wal_size"; fi
  if [ -n "$checkpoint_timeout" ]; then set -- "$@" -c "checkpoint_timeout=$checkpoint_timeout"; fi

  libraries=""
  if [ "$diagnostics" = true ]; then
    libraries=pg_stat_statements
    set -- "$@" -c track_wal_io_timing=on
  fi
  if [ "$explain" = true ]; then
    libraries="${libraries:+$libraries,}auto_explain"
    # Sample the actual application statements, including their buffer usage, without parameter values.
    set -- "$@" \
      -c auto_explain.log_min_duration=0 \
      -c auto_explain.log_analyze=on \
      -c auto_explain.log_buffers=on \
      -c auto_explain.log_timing=off \
      -c "auto_explain.sample_rate=$explain_sample_rate" \
      -c auto_explain.log_parameter_max_length=0 \
      -c log_autovacuum_min_duration=0
  fi
  if [ -n "$libraries" ]; then set -- "$@" -c "shared_preload_libraries=$libraries"; fi
  cgroup_namespace=""
  if [ "$diagnostics" = true ]; then cgroup_namespace=--cgroupns=private; fi
  docker run --detach --name "$postgres" --network "$name" --network-alias postgres ${cgroup_namespace:+"$cgroup_namespace"} \
    --env POSTGRES_PASSWORD=test "$postgres_image" postgres "$@" >/dev/null

  attempts=0
  until docker exec "$postgres" pg_isready -q -h 127.0.0.1 -U postgres -d postgres; do
    attempts=$((attempts + 1))
    if [ "$attempts" -ge 60 ]; then
      printf 'PostgreSQL did not become ready\n' >&2
      exit 1
    fi
    sleep 1
  done
}

# Enable statement statistics before any application connections.
create_diagnostics_extension() {
  if [ "$diagnostics" = true ]; then
    docker exec "$postgres" psql -X -q -v ON_ERROR_STOP=1 -U postgres -d postgres \
      -c 'CREATE EXTENSION IF NOT EXISTS pg_stat_statements'
  fi
}

# Start each role and collect matching listener endpoints.
start_replicas() {
  # Use production durability settings, real workers, and metrics; omit debug/access logs.
  setup_token=$(openssl rand -hex 32)
  encryption_key=$(openssl rand -base64 24)
  bases=""
  metrics_urls=""
  containers=""
  observer_metrics=""
  observer_containers=""
  replica=1
  while [ "$replica" -le "$replicas" ]; do
    app="$name-app-$replica"
    apps="${apps:+$apps }$app"
    role=server,ingestion,scheduler,dispatcher,maintenance
    if [ "$layout" = split ]; then
      role=ingestion
      if [ "$replica" -eq $((replicas - 1)) ]; then role=server; fi
      if [ "$replica" -eq "$replicas" ]; then role=scheduler,dispatcher,maintenance; fi
    fi
    set --
    if [ -n "$cpus" ]; then set -- "$@" --cpus "$cpus"; fi
    if [ -n "$memory" ]; then set -- "$@" --memory "$memory"; fi
    if [ "$profile_mode" != off ] && [ "$replica" -eq 1 ]; then
      set -- "$@" --publish 127.0.0.1::6060 \
        --env "ECHO_PROFILE__LISTEN_ADDRESS=0.0.0.0:6060" \
        --env "ECHO_PROFILE__MODE=$profile_mode" \
        --env "ECHO_PROFILE__TOKEN=$profile_token"
    fi
    docker run --detach --name "$app" --network "$name" "$@" \
      --publish 127.0.0.1::8082 --publish 127.0.0.1::8081 \
      --env ECHO__DATABASE_URL='postgres://postgres:test@postgres:5432/postgres?sslmode=disable' \
      --env ECHO__DATABASE_MAX_CONNS="$pool_per_replica" \
      --env ECHO__SETUP_TOKEN="$setup_token" \
      --env ECHO__RECEIVER_ENCRYPTION_KEY="$encryption_key" \
      --env ECHO__METRICS=true \
      --env ECHO__MAINTENANCE_INTERVAL="$maintenance_interval" \
      --env ECHO__PING_HISTORY_LIMIT="$ping_history_limit" \
      --env ECHO__INGESTION_BATCH_SIZE="$ingestion_batch_size" \
      --env ECHO__INGESTION_BATCH_DELAY="$ingestion_batch_delay" \
      --env ECHO__INGESTION_WORKERS="$ingestion_workers" \
      --env ECHO__INGESTION_QUEUE_SIZE="$ingestion_queue_size" \
      --env ECHO__SCHEDULER_BATCH_SIZE="$scheduler_batch_size" \
      --env ECHO__ROLES="$role" \
      "$image" >/dev/null
    ingestion_address=$(docker port "$app" 8082/tcp)
    management_address=$(docker port "$app" 8081/tcp)
    if [ "$profile_mode" != off ] && [ "$replica" -eq 1 ]; then
      profile_address=$(docker port "$app" 6060/tcp)
      profile_url="http://$profile_address"
    fi
    base="http://$ingestion_address"
    management="http://$management_address"

    attempts=0
    until curl --fail --silent --max-time 2 "$management/readyz" >/dev/null; do
      attempts=$((attempts + 1))
      if [ "$attempts" -ge 60 ]; then
        printf 'Echo did not become ready\n' >&2
        exit 1
      fi
      sleep 1
    done

    if [ "$role" = server ] || [ "$role" = scheduler,dispatcher,maintenance ]; then
      observer_metrics="${observer_metrics:+$observer_metrics,}$management/metrics"
      observer_containers="${observer_containers:+$observer_containers,}$app"
    else
      bases="${bases:+$bases,}$base"
      metrics_urls="${metrics_urls:+$metrics_urls,}$management/metrics"
      containers="${containers:+$containers,}$app"
    fi
    replica=$((replica + 1))
  done
}

# Check all management endpoints for the elected scheduler.
has_leader() {
  for app in $apps; do
    address=$(docker port "$app" 8081/tcp)
    if curl --fail --silent --max-time 5 "http://$address/metrics" | grep -q '^echo_worker_leader 1$'; then return 0; fi
  done
  return 1
}

# Wait for scheduler leadership before measurement.
wait_for_leader() {
  # Wait for the normal scheduler to acquire leadership before collecting measurements.
  attempts=0
  until has_leader; do
    attempts=$((attempts + 1))
    if [ "$attempts" -ge 60 ]; then
      printf 'Echo worker did not become ready\n' >&2
      exit 1
    fi
    sleep 1
  done
}
