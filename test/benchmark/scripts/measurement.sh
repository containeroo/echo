#!/bin/sh
# Launch the load generator with the configured workload and diagnostic options.
# Sourced by run.sh; do not execute directly.

# Run the measured load and publish its verified report.
run_benchmark() {
  # The load generator captures diagnostics around the measured phase, excluding warmup.
  printf 'Deployment: %s | Echo processes: %s | database pool: %s\n' "$layout" "$replicas" "$db_connections"
  printf 'Echo: %s | Management: %s\n' "$bases" "$metrics_urls"
  printf 'Load generator location: %s\n' "$client_location"
  set --
  if [ "$client_location" = docker ]; then
    set -- --client-network "$name" --client-image "$client_image" --client-container "$client_container"
  fi
  if [ -n "$observer_metrics" ]; then
    set -- "$@" --observer-metrics-url "$observer_metrics" --observer-containers "$observer_containers"
  fi
  if [ "$diagnostics" = true ]; then
    set -- "$@" --diagnostics-interval "$diagnostics_interval"
  fi
  if [ "$analyze_after_warmup" = true ]; then set -- "$@" --analyze-after-warmup=true; fi
  if [ "$explain" = true ]; then set -- "$@" --explain-sample-rate "$explain_sample_rate"; fi
  if [ "$profile_mode" != off ]; then
    printf 'Runtime profiling: %s, %s, first ingestion replica (diagnostic run)\n' "$profile_mode" "$profile_duration"
    set -- "$@" --profile-mode "$profile_mode" --profile-url "$profile_url" --profile-duration "$profile_duration"
  fi
  ECHO_BENCHMARK_PROFILE_TOKEN="$profile_token" "$workdir/echo-benchmark" run --url "$bases" --metrics-url "$metrics_urls" --ids "$workdir/ids" \
    --concurrency "$concurrency" --duration "$duration" --warmup "$warmup" \
    --echo-container "$containers" \
    --postgres-container "$postgres" --postgres-image "$postgres_image" \
    --database-connections "$db_connections" --history-per-signal "$history_per_signal" \
    --ping-history-limit "$ping_history_limit" \
    --expired-history-per-signal "$expired_history_per_signal" --event-age-index "$event_age_index" \
    --ingestion-batch-size "$ingestion_batch_size" --ingestion-batch-delay "$ingestion_batch_delay" \
    --ingestion-workers "$ingestion_workers" --ingestion-queue-size "$ingestion_queue_size" \
    --outage-signals "$outage_signals" --expected-batch-size "$expected_batch_size" \
    --scheduler-batch-size "$scheduler_batch_size" \
    --revision "$revision" --topology "$layout" --process-count "$replicas" \
    --cpus-per-process "$cpus" --memory-per-process "$memory" \
    --output "$results_dir/$output" --summary="$summary" "$@"
}
