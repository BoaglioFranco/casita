# Outbox reader option A: Debezium + Kafka

Created: 2026-12-06. Status: proposal, not chosen.
Compare with [outbox-reader-polling-relay.md](outbox-reader-polling-relay.md).
Background and settled decisions: [events-and-notification-model.md](events-and-notification-model.md),
section "Schedule ingestion decisions".

## Current state (both options start here)

- The API writes one `schedule.snapshot` row to its `outbox` table in the same
  transaction as every calendar event create, update, and delete
  (`api/internal/calendar/calendar_service.go`). Integration tests prove the
  atomicity.
- Nothing reads the outbox yet. Nothing in the notification service ingests
  schedules; `notification_schedules` is only read by the job generator.

## Architecture

```text
API transaction ──► outbox table ──► Postgres WAL
                                        │ logical replication (pgoutput)
                                        ▼
                         Kafka Connect + Debezium Postgres connector
                         (outbox event router SMT)
                                        │ key = aggregate_id
                                        ▼
                     Kafka topic outbox.event.calendar_event
                                        │ consumer group "notifications"
                                        ▼
         notifications consumer ──► ingest transaction ──► commit offset
```

The API needs no further code changes. Delivery is at least once; the
consumer's version check makes duplicates harmless. Keying by `aggregate_id`
keeps every message for one event in one partition, in commit order.

## Work

Production runs on Kubernetes; manifests live in the separate `homelab-infra`
repository (`apps/casita/`). Local development still uses this repository's
`compose.yml`. Infrastructure changes are needed in both.

### 1. Postgres for logical replication

Settings: `wal_level=logical`, `max_replication_slots`, `max_wal_senders`, and
`max_slot_wal_keep_size` (bounds WAL retained for a stalled connector; see
Risks). Changing `wal_level` requires a Postgres restart.

- **Production:** Casita's Postgres is a plain Deployment (`postgres:18.6`,
  `apps/casita/postgres-deployment.yaml`) on a 5Gi `local-path-retain` PVC.
  Two ways to configure it:
  - Add the settings as container `args` (`-c wal_level=logical`, ...) and
    create the replication role and publication with a script, like the
    existing `scripts/apply-*` helpers.
  - Move Casita's Postgres to a CloudNativePG `Cluster`. The operator is
    already installed for Immich. Settings go in `spec.postgresql.parameters`,
    the replication role in `managed.roles`, and the publication can be
    declared as a CNPG `Publication` resource (verify it is available in the
    installed CNPG version). Fully declarative, but it means moving the
    existing Casita database (users, lists) to the new cluster.
- **`max_slot_wal_keep_size` must stay well below the 5Gi PVC** (e.g. 1GB), or a
  stalled connector can fill the volume and stop the database.
- **Local development:** add the same settings to the Postgres service's
  `command` in `compose.yml`.
- Replication role: `REPLICATION LOGIN`, `SELECT` on `outbox` only; its
  password goes in Infisical and is applied like the other secrets. Creating it
  needs superuser, which API migrations do not have.

### 2. Kafka and Kafka Connect

- **Production:** run them with the Strimzi operator:
  - `Kafka` plus `KafkaNodePool` for a single combined KRaft node (no
    ZooKeeper), with resource requests/limits and a PVC on
    `local-path-retain`.
  - `KafkaConnect` with the Debezium Postgres connector plugin. Strimzi can
    build an image containing the plugin and push it to a registry (GHCR is
    already used), or you can reference a prebuilt image.
  - Kafka is reachable only inside the cluster.
- **Local development:** a single KRaft broker and a Debezium Connect container
  in `compose.yml`, heap-capped.
- **Verify before committing to this option:** the Strimzi version supports
  your Kubernetes version and the Kafka version you pick, and the Debezium
  version supports PostgreSQL 18. Expected extra memory is roughly 1.5–2 GB;
  this is an estimate, not measured.

### 3. Connector configuration

- **Production:** declare the connector as a Strimzi `KafkaConnector` resource
  in `homelab-infra`, so its config is versioned and applied like any other
  manifest. The replication password is read from a Kubernetes secret, not
  written into the manifest.
- **Local development:** register the same config through the Connect REST API
  with a script or Make target.
- Outbox event router settings must map the snake_case columns
  (`table.field.event.id`, `table.field.event.key=aggregate_id`,
  `table.field.event.payload`, route by `aggregate_type`). How the
  `event_type` column is exposed (dedicated setting vs. a header via
  additional placement) differs between Debezium versions; check the docs for
  the pinned version. A reported bug requires setting the event ID field
  explicitly when the key column is renamed (DBZ-8887).
- Decide how the `JSONB` payload is emitted (string vs. expanded JSON) and pick
  matching converters.
- **Checkpoint:** create an event locally and see the message on the topic
  with a CLI consumer before writing any Go.

### 4. Notification service consumer

- Go Kafka client: `franz-go` (pure Go, maintained, solid consumer groups).
- One consumer group; process records in order per partition.
- For each record: decode `ScheduleSnapshot`, run the ingest transaction (see
  below), then commit the offset. Commit only after the transaction commits.
- A record that cannot be decoded or permanently fails: decide between a
  dead-letter topic and logging + skipping. Never block the partition forever.
- Graceful shutdown alongside the existing scheduler workers in `cmd/main.go`.

### 5. Ingest logic (same in both options)

In one notification-service transaction:

- Upsert the schedule only if the incoming version is newer:
  `INSERT ... ON CONFLICT (schedule_id) DO UPDATE ... WHERE
  notification_schedules.schedule_version < EXCLUDED.schedule_version`.
  Zero rows affected means a stale or duplicate message: acknowledge and skip.
- Replace recipients (delete + insert) and write the notification content.
  Decide whether the `notifications` row is updated in place or a new row is
  created per version.
- For a deleted snapshot, set `deleted = true` and the new version.
- Expand jobs for the changed schedule immediately (now → generation horizon),
  so a reminder due before the next hourly generation run is not missed. Jobs
  for old versions are already cancelled by the job worker's version check.
- **Schema issue:** `notification_schedules` has `NOT NULL` `starts_at`,
  `reminder_offset_minutes`, and `notification_id`, so a deleted snapshot for a
  schedule never seen before cannot be stored. Needs a migration (nullable
  columns with a `CHECK` that they are set unless `deleted`). With per-key Kafka
  ordering this case is rare, but redelivery after offset loss can still cause
  it.

### 6. Outbox cleanup

Debezium reads the WAL and never deletes rows. Either delete each row in the
same transaction right after inserting it (Debezium still captures the insert;
table stays empty), or a periodic job deletes rows older than N days (keeps
recent rows for debugging). Recommended to start with the periodic job.

## Testing

- Unit: snapshot decoding and version-skip decisions.
- Integration (notification service, real Postgres): ingest applies newer
  versions, ignores stale/duplicate ones, handles deleted snapshots including
  never-seen schedules, expands jobs immediately.
- End-to-end smoke test (manual or scripted against the local Compose stack):
  create, update, delete an event and observe schedule state in the
  notifications database.
- Kafka itself is not mocked in unit tests; consumer wiring is covered by the
  smoke test.

## Risks and operations

- **Replication slot WAL growth:** if Connect is down, Postgres retains WAL for
  the slot and can fill the disk. `max_slot_wal_keep_size` caps it; past the
  cap the slot is invalidated and the connector needs a resnapshot or reset.
  Monitor slot lag.
- **Disk usage** from Kafka logs and extra WAL. Casita's Postgres PVC is only
  5Gi; set topic retention low and size the Kafka PVC deliberately.
- **More moving parts** (Strimzi operator, Kafka, Connect, connector config)
  where misconfiguration often fails silently ("connector running, no
  messages"), configured twice: Kubernetes for production, Compose for local
  development.
- Upgrades of Postgres major versions must account for the replication slot.

## Effort (estimate)

About 3–5 days for someone new to Kafka/Debezium, mostly infrastructure and
connector configuration across Kubernetes and the local Compose setup. More if
Casita's Postgres moves to CloudNativePG at the same time. Nothing built here
is thrown away later.

## Portfolio value

Change data capture from the WAL, Kafka partitioning by aggregate key,
consumer groups and offset commits, at-least-once delivery with an idempotent
consumer, running stateful infrastructure on Kubernetes with operators
(Strimzi, optionally CloudNativePG), declared in Git.
