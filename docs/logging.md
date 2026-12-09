# Logs, history and retention

Every node archives the logs of the containers it runs, so the dashboard can
show previous deployments after their containers are gone.

## Where logs live

```
<data-dir>/logs/<service>/<deployment>/<replica>.log
<data-dir>/logs/<service>/<deployment>/<replica>.meta.json
```

Files are JSON lines (`t` unix nanoseconds, `s` stream, `l` line). The archiver
polls local containers every 15 seconds and performs a final pass immediately
before a container is stopped or removed. A small amount of output can therefore
be missing from the archive during the last few seconds of a live tail; the
Logs tab's live mode reads Docker directly.

Build output is stored separately under `<data-dir>/builds/logs/<build>.log`.

## Retention

The default retention is **30 days**. Override it per node with:

```sh
AX_LOG_RETENTION_DAYS=14
```

The value is clamped to 1–365 days. Pruning runs hourly. Logs for replicas that
are still running, and for builds that are still executing, are never pruned.

Logs are node-local: they are not part of cluster snapshots, and they are lost
if a node's data directory is lost. Historical requests fan out to every other
online node, so logs for a replica remain available while that node is up.

Retention is time-based, not size-based. A chatty service can still fill a
node's disk within 30 days; monitor the data directory and lower
`AX_LOG_RETENTION_DAYS` if necessary.

## Search

The service **Logs** tab can:

- switch between the live deployment and previous deployments;
- replay retained history for a deployment;
- search the retained archive for a substring, newest matches first, over
  1 hour, 24 hours, 7 days or 30 days.

Search covers archived lines. Live output produced since the last archiver pass
(up to ~15 seconds) may not appear in search results yet.
