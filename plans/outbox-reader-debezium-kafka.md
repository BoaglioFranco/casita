# Outbox reader: Debezium + Kafka

Created: 2026-12-06. Status: **chosen**. Infrastructure built and deployed
2026-12-07; Go consumer not started. The alternative was
[outbox-reader-polling-relay.md](outbox-reader-polling-relay.md).
Background and settled decisions: [events-and-notification-model.md](events-and-notification-model.md),
section "Schedule ingestion decisions".

## Architecture

```text
API transaction ──► outbox table ──► Postgres WAL
                                        │ logical replication (pgoutput),
                                        │ slot + publication "casita_outbox"
                                        ▼
            Kafka Connect: Debezium Postgres connector + outbox event router
                                        │ key = aggregate_id
                                        ▼
                         Kafka topic casita.calendar_event
                                        │ consumer group (e.g. "notifications")
                                        ▼
         notifications consumer ──► ingest transaction ──► commit offset
```

Delivery is at least once; the consumer's version check makes duplicates
harmless. Keying by `aggregate_id` keeps every message for one event in one
partition, in commit order.

- **Production** (`homelab-infra`, `apps/casita/` and `apps/strimzi/`): the
  Strimzi operator manages:
  - a single-node Kafka cluster `casita` (KRaft, one node as broker and
    controller)
  - the topic, as a `KafkaTopic`
  - a `KafkaConnect` cluster running image `casita-kafka-connect`
  - the connector, as a `KafkaConnector`
- **Connect image:** built from `kafka-connect/Dockerfile` (Strimzi's Kafka
  image plus the Debezium Postgres plugin) by the "Publish images" workflow, like
  the other images.
- **Local** (`compose.yml`): one `apache/kafka` container (same Kafka version)
  and a `quay.io/debezium/connect` worker. `dev.sh start` registers the
  connector from `debezium/casita-outbox-connector.json` through the Connect
  REST API (port 8083).

Connector settings are duplicated: `debezium/casita-outbox-connector.json`
locally and the `KafkaConnector` in `homelab-infra/apps/casita/kafka-connect.yaml`.
Only the connection settings (host, credentials, TLS) and the publication
autocreate mode differ. Change both together.

Settings that matter, and why:

| Setting | Why |
| --- | --- |
| `snapshot.mode=no_data` | Start from the current WAL position; never copy existing outbox rows. |
| `skipped.operations=u,d,t` | Only inserts are messages. Outbox cleanup deletes are ignored. |
| `heartbeat.interval.ms` + `heartbeat.action.query` (`pg_logical_emit_message`) | The slot only advances when Debezium sees a change in the `casita` database. Without a heartbeat, writes in the `notifications` database make the slot hold WAL until it is invalidated. Verified locally. |
| `message.prefix.exclude.list=heartbeat` | Heartbeat messages advance the slot but are not published. |
| `extended.headers.enabled=false` | Drops Debezium's internal `__debezium.context.*` headers. |
| `route.topic.replacement=casita.${routedByValue}` | Topic name. |
| `key.converter=StringConverter`, `value.converter=JsonConverter` without schemas | Plain key and plain JSON value. |
| `max_slot_wal_keep_size=1GB` (Postgres) | Caps WAL held by a stalled slot. |

The production `debezium` database role has only `LOGIN` and `REPLICATION`.
A local test confirmed it needs no `SELECT` on `outbox`. Production declares
the publication as a CloudNativePG `Publication`; locally Debezium creates it.

## Message contract

Captured from the local stack:

```text
topic:     casita.calendar_event   (3 partitions, 7-day retention)
key:       0193a000-0000-7000-8000-00000000c0de
headers:   id=01a24e76-f8eb-7613-ab21-8b30a87484b4, event_type=schedule.snapshot
value:     {"deleted":false,"version":1,"schedule":{"starts_at":"2026-12-10T18:00:00Z","reminder_offset_minutes":30},"recipients":[{"user_id":"0193a000-0000-7000-8000-0000000000a1"}],"schedule_id":"0193a000-0000-7000-8000-00000000c0de","notification":{"body":"Starts in 30 minutes","title":"Dentist"}}
tombstone: {"deleted":true,"version":3,"schedule_id":"0193a000-0000-7000-8000-00000000c0de"}
```

- **Key:** the event ID as a plain UUID string.
- **Headers:** plain strings. `id` is the outbox row ID, usable for
  deduplication or logging. `event_type` is `schedule.snapshot`.
- **Value:** the API's `ScheduleSnapshot` as a plain JSON object. Debezium
  drops `null` fields (e.g. `recurrence_rule` when not set), so treat a missing
  field and `null` the same; a pointer field in Go does this. Key order is not
  preserved.
- **Bootstrap address:** `localhost:9092` locally (Go services run on the
  host), `casita-kafka-bootstrap:9092` in production (same namespace).

The local topic contains three test messages for the fake event
`0193a000-0000-7000-8000-00000000c0de`: versions 1, 2, and 3 (deleted).

## Go work (notification service)

### 1. Consumer

- Go Kafka client: `franz-go` (pure Go, maintained, solid consumer groups).
- One consumer group; process records in order per partition.
- For each record: decode `ScheduleSnapshot`, run the ingest transaction (see
  below), then commit the offset. Commit only after the transaction commits.
- A record that cannot be decoded or permanently fails: decide between a
  dead-letter topic and logging + skipping. Never block the partition forever.
- Graceful shutdown alongside the existing scheduler workers in `cmd/main.go`.
- Broker address from configuration (e.g. a `KAFKA_BROKERS` variable). Add it
  to `notifications/.env.example`, `notifications/.env`, and Infisical
  `/notifications` (`casita-kafka-bootstrap:9092`), then rerun the
  notifications secret script in `homelab-infra`.

### 2. Ingest logic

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

### 3. Outbox cleanup (API)

Debezium reads the WAL and never deletes rows. A periodic job in the API
deletes rows older than N days (keeps recent rows for debugging). Debezium
ignores the deletes (`skipped.operations`).

## Testing

- Unit: snapshot decoding and version-skip decisions.
- Integration (notification service, real Postgres): ingest applies newer
  versions, ignores stale/duplicate ones, handles deleted snapshots including
  never-seen schedules, expands jobs immediately.
- End-to-end against the local stack: create, update, delete an event in the
  UI and observe schedule state in the notifications database.
- Watch the topic and the connector locally:

  ```sh
  docker compose exec kafka /opt/kafka/bin/kafka-console-consumer.sh \
    --bootstrap-server localhost:29092 --topic casita.calendar_event \
    --from-beginning --formatter-property print.key=true \
    --formatter-property print.headers=true
  curl -s http://127.0.0.1:8083/connectors/casita-outbox/status
  ```

## Risks and operations

- **Replication slot invalidated** if the connector is down long enough for
  1 GB of WAL to accumulate. Recovery is in `homelab-infra/apps/casita/README.md`.
  Changes made in between are not sent; the next change to an event sends its
  full state.
- **Connector settings duplicated** between local JSON and the Kubernetes
  `KafkaConnector`.
- Kafka is plaintext without authentication, reachable only inside the
  cluster (production) or on 127.0.0.1 (local). A NetworkPolicy is a
  follow-up.
- Postgres major upgrades must account for the replication slot.
