# Echo

<p align="center">
  <img src="web/static/assets/logo.svg" alt="echo" width="240" />
</p>

Echo is a self-hosted dead man's switch for scheduled jobs, backups, scripts and monitoring systems. It notifies you when expected pings stop or a job reports a failure, and when signals recover.

Echo succeeds [Heartbeats](https://github.com/containeroo/heartbeats) with durable PostgreSQL storage, flexible schedules and group-based access.

[Documentation](https://containeroo.github.io/echo/) · [REST API](docs/openapi.yaml)

![Echo signals dashboard with example signals](docs/assets/dashboard.png)

## Features

- Interval and cron schedules with configurable grace periods.
- Permanent ping URLs, custom aliases, bearer authentication and explicit failure reporting.
- Webhook and email notifications with custom templates and optional webhook signing.
- Group permissions, global receivers and encrypted reusable secrets.
- Personal, group and instance API tokens with read-only or read/write access.
- Local, OpenID Connect (OIDC) and trusted-proxy authentication.
- PostgreSQL persistence, high availability and Prometheus metrics.
- Declarative group, secret, receiver and signal configuration from a YAML directory.

## Capabilities

Echo batches ordinary pings into durable PostgreSQL transactions by default and uses set-based deadline processing with a single elected scheduler. It requires no external message broker.

In local PostgreSQL 19 benchmarks, Echo processed approximately **25,300 pings/sec** with one combined process and **90,900 pings/sec** with four ingestion processes in a split deployment (p99 28 ms). A separate scheduler benchmark completed 100,000 missing transitions in **8.8 seconds**, including fixture admission, while accepting approximately 80,400 ordinary pings/sec across the measurement window.

These are individual local measurements with different workloads and settings, not a direct scaling comparison or production capacity guarantee. The highest ingestion and scheduler figures used explicitly tuned settings; see the [benchmark details and commands](docs/content/reference/development.md#example-results).

The default configuration uses 64 pings per batch, a 2ms collection delay, two ingestion workers and up to 256 signals per scheduler transaction. See [Performance](docs/content/reference/performance.md) for benchmark charts and the rationale behind these defaults, and [Deployment tuning](docs/content/administration/deployment.md#ingestion-tuning) to adjust them.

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
  -e ECHO__DATABASE_URL \
  -e ECHO__SETUP_TOKEN \
  -e ECHO__RECEIVER_ENCRYPTION_KEY \
  -e ECHO__PUBLIC_URL=http://localhost:8080 \
  ghcr.io/containeroo/echo:latest
```

Keep the encryption key unchanged across restarts and replicas. Echo uses the generated string literally, without Base64 decoding, to protect receiver settings and stored secrets. See [Receiver encryption key](docs/content/administration/configuration.md#receiver-encryption-key) for details.

The database hostname must resolve from the container. If PostgreSQL runs in another Docker container, attach Echo to its Docker network with `--network <network>`. Adjust the database TLS settings for your deployment. Pin a published release tag instead of `latest` for production.

Open [http://localhost:8080/setup](http://localhost:8080/setup), create your administrator using the setup token, then create a group, a receiver and a signal. Copy the signal's ping URL from the dashboard.

```sh
# Replace with your signal's ping URL.
PING_URL="http://localhost:8080/ping/<id>"

# Report success.
curl --fail -X POST "$PING_URL"

# Report failure immediately.
curl --fail -X POST "$PING_URL/fail"
```

For configuration, authentication, production deployments and API usage, see the [documentation](https://containeroo.github.io/echo/).

## License

Echo is source-available under the [PolyForm Shield License 1.0.0](LICENSE). You may self-host and use Echo internally, including for commercial purposes. The license restricts providing competing products or services, including those offered free of charge.
