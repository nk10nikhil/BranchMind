# Private queue health

Use `BM_QUEUE_METRICS=1 make control` on an unprivileged local Linux account. The coordinator prints a JSON message named `private queue metrics ready`. Copy its `socket` field into `SOCKET` in another terminal on the same host and account.

```sh
curl --disable --fail --silent --show-error --max-time 3 --noproxy '*' \
  --unix-socket "$SOCKET" http://localhost/metrics
```

Omit the setting or set it to `0` to disable collection. Other values fail startup. Each process creates a fresh mode 0700 directory under /tmp and a mode 0600 Unix socket. Normal shutdown removes both. The coordinator accepts no TCP connections. The socket trusts processes running as the same user. Do not mount or forward it to browsers or other tenants.

## Interpretation

All nine Prometheus text gauges use the `branchmind_` prefix and have no labels. The database snapshot aggregates across tenants. Keep access private.

| Gauge suffix | Meaning |
|---|---|
| queue_ready_jobs | Unleased unfinished jobs within their deadline and attempt budget whose retry delay elapsed. Includes jobs waiting for a slot. Excludes retired service work. |
| queue_oldest_ready_seconds | Whole seconds since the oldest ready job became available, zero when none are ready. Recovery resets availability on retry. |
| queue_active_leases | Unfinished jobs with an unexpired lease. |
| queue_recovery_jobs | Unfinished jobs awaiting recovery after lease or deadline expiry. A job with both conditions counts once. |
| outbox_pending_messages | Run notifications with no delivery timestamp. Local operation can accumulate these without a delivery consumer. |
| github_pending_deliveries | Pending provider work including claimed items and deferred retries. Excludes superseded, dead and sent work. |
| github_retired_jobs | Unfinished provider jobs awaiting cancellation. Investigate a sustained backlog across multiple one-second sweeps. |
| coordinator_pool_acquired | Connections in use by this coordinator immediately before the scrape. |
| coordinator_pool_limit | Maximum connections in its pool. |

Use at most one collector per coordinator. A single SQL statement reads the two outboxes and unfinished jobs. A concurrent scrape or failed query returns 503. Collection has a 750 ms deadline including pool waits. Treat a missed scrape as unavailable evidence. The first seven gauges refer to shared database state, so never sum them across replicas. A suggested sampling interval is 15 seconds. Follow the [stuck run procedure](runbooks.md#stop-and-recover) for sustained age over 30 seconds. Verify recovery and lease counts if queue age looks healthy while jobs time out.

## Verification and limits

Run `make test-control` with the private disposable cluster. The tests include two synthetic organizations, pending and expired leases, delayed jobs, unsent events, cancellation, overload, a blocked PostgreSQL read, response redaction, local mode and socket lifecycle. A temporary exclusive lock is rolled back in the disposable test transaction.

This collector covers local queue and pool health only. Production authentication, telemetry export, tracing, dashboards fed by active infrastructure and alert delivery still require separate verification.
