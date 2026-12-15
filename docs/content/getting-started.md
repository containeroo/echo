# Getting started

Choose [Docker Compose](administration/deployment.md#docker-compose) if you need PostgreSQL as well, or Docker if you already have a database. For Kubernetes, see [Deployment](administration/deployment.md#kubernetes).

## Docker

Run the published Echo image without building from source. Docker and OpenSSL are required.

Echo requires a reachable PostgreSQL database. Replace the example connection URL with your database credentials and hostname (not `localhost` inside the container). Generate the setup token and encryption key once, then keep them securely for subsequent starts.

```sh
export ECHO__DATABASE_URL='postgres://echo:CHANGE_ME@postgres:5432/echo?sslmode=require'
# Setup token: at least 32 bytes until setup is complete; this generates 64 hex characters.
export ECHO__SETUP_TOKEN="$(openssl rand -hex 32)"
# Receiver encryption key: exactly 32 literal bytes, not Base64-decoded.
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

The database hostname must resolve from the container. If PostgreSQL runs in another Docker container, attach Echo to its Docker network with `--network <network>`. Adjust the database TLS settings for your deployment. Pin a published release tag instead of `latest` for production.

If you do not already have PostgreSQL, use the [Docker Compose example](administration/deployment.md#docker-compose). For a cluster deployment, see [Kubernetes](administration/deployment.md#kubernetes). Set the public URL to your actual external address when deploying behind a reverse proxy.

## Create the first signal

1. Open `http://localhost:8080/setup` and use your setup token to create the first administrator.
2. Create a group under Groups.
3. Open the group and create a receiver (Webhook or Email).
4. Create a signal named **Nightly backup**, set the interval to `24h` and the grace period to `30m`, and select the receiver.
5. Copy the ping URL from Signals.

With this schedule, Echo expects a successful report every 24 hours and allows another 30 minutes before marking the signal Missing. New signals wait for their first ping unless you choose **Save and start now**. Use **Test** on the saved receiver to check delivery without affecting monitoring history.

```sh
PING_URL='http://localhost:8082/ping/<generated-uuid>'
curl --fail -X POST "$PING_URL"
```

Replace the example UUID with the actual copied URL. The signal becomes Active. To test an immediate failure, send:

```sh
curl --fail -X POST "$PING_URL/fail"
```

The signal becomes Missing. Send another successful ping to restore it:

```sh
curl --fail -X POST "$PING_URL"
```

Open **History** to inspect the transitions and notification attempts. Notifications are delivered according to the receiver's event preferences. For a real backup script, see [Scheduled job example](guides/signal.md#scheduled-job-example).

## Next steps

Use [echoctl](echoctl/overview.md) to monitor real workloads without writing your own reporting wrapper.

Read [Signals](guides/signal.md), [Receivers](guides/receiver.md) and [Secrets](guides/secrets.md). For a persistent deployment, follow [Deployment](administration/deployment.md) and back up the database and encryption key.
