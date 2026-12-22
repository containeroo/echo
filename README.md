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

Echo acknowledges each ping after PostgreSQL commits it. The benchmark checks HTTP acknowledgements against commit counters and stored history.

| Deployment                             | Duration | Committed pings/sec |    p50 |    p95 |    p99 |
| :------------------------------------- | -------: | ------------------: | -----: | -----: | -----: |
| Single process                         |    1 min |              52,733 |  16 ms |  38 ms |  44 ms |
| Single process                         |   15 min |              51,380 |  18 ms |  36 ms |  42 ms |
| Four ingestion replicas, six processes |    1 min |             113,763 |   9 ms |  15 ms |  24 ms |
| Four ingestion replicas, six processes |   15 min |              99,097 |  10 ms |  16 ms |  26 ms |

Over the final five minutes of the 15-minute runs, the single process averaged **50,983 pings/sec** and the distributed deployment averaged **93,537 pings/sec**. All four runs used the production ring with 16 pings per row. No requests failed and no signal exceeded its retention limit. See [Performance](docs/content/reference/performance.md) for the benchmark methodology.

Run both deployments for 1 and 15 minutes each with Docker, Go, curl and OpenSSL.

```sh
make benchmark-performance
```

The four runs take 32 minutes plus warmup and setup. Each uses 100,000 signals, 1,024 clients and a limit of 500 pings per signal. Reports go to `test/benchmark/results/performance-{combined,split}-{1m,15m}.json`.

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
