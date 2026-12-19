# Echo

<p align="center">
  <img src="web/static/assets/logo.svg" alt="echo" width="240" />
</p>

Echo is a self-hosted monitoring platform for scheduled jobs, backups, scripts and recurring processes. It combines dead man's switch monitoring with execution tracking, runtime warnings, heartbeat and progress monitoring, failure diagnostics and reliable notifications.

Echo succeeds [Heartbeats](https://github.com/containeroo/heartbeats) with durable PostgreSQL storage, flexible schedules and group-based access.

[Documentation](https://containeroo.github.io/echo/) · [echoctl](https://containeroo.github.io/echo/echoctl/overview/) · [REST API](docs/openapi.yaml)

![Echo signals dashboard with example signals](docs/assets/dashboard.png)

## Features

- **Signal monitoring** — Interval and timezone-aware cron schedules, configurable grace periods, failure reporting, pauses and recovery detection.
- **Execution monitoring** — Start and completion reports, exit codes, runtime warnings, automatic runtime degradation detection, heartbeats and progress tracking.
- **Execution diagnostics** — Optional failure messages, success summaries and progress messages.
- **Notifications** — Webhook and email receivers, popular integration presets, customizable templates and durable delivery with retries.
- **History and availability** — Execution history, activity timelines, downtime statistics and notification diagnostics.
- **Multi-user access** — Group-based permissions, local authentication, OIDC and trusted-proxy authentication.
- **Automation** — Scoped API tokens, REST API and declarative YAML configuration.
- **[Status pages and badges](docs/content/administration/deployment.md#public-status-and-badges)** — Publish selected signals on a dedicated listener with embeddable status and availability badges.
- **Scalability** — Durable PostgreSQL storage, high availability, independently deployable runtime roles and Prometheus metrics.

See the [complete feature list](https://containeroo.github.io/echo/features/) for details.

## Command-line client and Go SDK

Use [echoctl](https://github.com/containeroo/echoctl) to monitor commands, send execution reports or manage resources declaratively. See the [echoctl documentation](https://containeroo.github.io/echo/echoctl/overview/). For Go applications, use `github.com/containeroo/echo/pkg/client` and the shared reporting contract in `pkg/protocol`. See [Go SDK](docs/content/reference/go-sdk.md).

## Performance

Echo is designed for high-throughput, durable signal monitoring using PostgreSQL without additional message brokers.

| Benchmark                                    |       Throughput | p99 latency |
| :------------------------------------------- | ---------------: | ----------: |
| Single Echo process                          | 25,300 pings/sec |       23 ms |
| Four ingestion replicas (six Echo processes) | 95,653 pings/sec |       27 ms |

The distributed results are medians across three 60-second runs. The single-process result is from an earlier run with a different workload. The distributed benchmark uses 100,000 signals, 10 million pre-existing history events and 1,024 concurrent HTTP clients with persistent connections. Every acknowledged ordinary ping is committed to PostgreSQL before the HTTP response is returned. The benchmark verifies HTTP acknowledgements against per-replica commit counters and persisted ping history. A separate scheduler benchmark processed 100,000 overdue signals in under 9 seconds, including fixture admission.

Reproduce the high-throughput workload using Docker, Go, curl and OpenSSL:

```sh
make benchmark-throughput
```

This runs the high-throughput profile once. To reproduce the full six-profile comparison with three runs per profile, use `make benchmark-ingestion BENCH_REPEATS=3`. Allow sufficient disk space for the disposable fixture. See [Performance](docs/content/reference/performance.md) for the benchmark environment, measurement methodology, detailed results and tuning recommendations.

## Getting started

Run the published Docker image with an existing PostgreSQL database. For a complete stack including PostgreSQL, see the [Docker Compose example](deploy/docker-compose.yaml). For Kubernetes, see the [combined](deploy/kubernetes/combined/) and [distributed](deploy/kubernetes/distributed/) deployment examples.

Echo requires a reachable PostgreSQL database. Replace the example connection URL with your database credentials and hostname (not `localhost` inside the container). Generate the setup token and encryption key once, then keep them securely for subsequent starts.

```sh
export ECHO__DATABASE_URL='postgres://echo:CHANGE_ME@postgres:5432/echo?sslmode=require'
# Setup token: at least 32 bytes until setup is complete; this generates 64 hex characters.
export ECHO__SETUP_TOKEN="$(openssl rand -hex 32)"
# AES-256-GCM requires exactly 32 bytes; this generates 32 random ASCII characters.
export ECHO__RECEIVER_ENCRYPTION_KEY="$(openssl rand -base64 24)"

docker run -d --name echo --restart unless-stopped \
  -p 127.0.0.1:8080:8080 \
  -p 127.0.0.1:8082:8082 \
  -e ECHO__DATABASE_URL \
  -e ECHO__SETUP_TOKEN \
  -e ECHO__RECEIVER_ENCRYPTION_KEY \
  -e ECHO__PUBLIC_URL=http://localhost:8080 \
  -e ECHO__INGESTION_PUBLIC_URL=http://localhost:8082 \
  ghcr.io/containeroo/echo:latest
```

Keep the encryption key unchanged across restarts and replicas. Echo uses the generated string literally, without Base64 decoding, to protect receiver settings and stored secrets. See [Receiver encryption key](docs/content/administration/configuration.md#receiver-encryption-key) for details.

The database hostname must resolve from the container. If PostgreSQL runs in another Docker container, attach Echo to its Docker network with `--network <network>`. Adjust the database TLS settings for your deployment. Pin a published release tag instead of `latest` for production.

Open [http://localhost:8080/setup](http://localhost:8080/setup), create your administrator using the setup token, then create a group, a receiver and a signal. Copy the signal's ping URL from the dashboard.

```sh
# Replace with your signal's ping URL.
PING_URL="http://localhost:8082/ping/<id>"

# Report success.
curl --fail -X POST "$PING_URL"

# Report failure immediately.
curl --fail -X POST "$PING_URL/fail"
```

For configuration, authentication, production deployments and API usage, see the [documentation](https://containeroo.github.io/echo/).

## License

[PolyForm Shield 1.0.0](LICENSE).
