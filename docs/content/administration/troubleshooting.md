# Troubleshooting

## Common symptoms

| Symptom                      | Check                                                                                                    |
| ---------------------------- | -------------------------------------------------------------------------------------------------------- |
| Signal remains Waiting       | Send a first ping or arm it immediately.                                                                 |
| Ping returns 401             | Use the signal's bearer token, not an API token.                                                         |
| Ping returns 404             | Verify the route prefix, permanent UUID or current alias.                                                |
| Missing notifications        | Check receiver assignments, notification event settings and pending deliveries.                          |
| Secret-backed delivery fails | Verify the reference exists, the binding is provisioned on every replica and the encryption key matches. |
| External login is denied     | Verify the provider group allowlist, identity mapping and registration policy.                           |
| Readiness fails              | Check PostgreSQL connectivity and application logs.                                                      |

Review logs without exposing bearer tokens or receiver credentials. Restrict access to logs because ping paths can contain identifiers for unsecured signals.

For external login problems, see [Authentication](authentication.md). For queued notifications, inspect the delivery attempts in [History](../guides/history.md); for health and metrics, see [Monitoring and metrics](monitoring.md).
