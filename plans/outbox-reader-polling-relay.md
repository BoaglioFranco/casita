# Outbox reader option B: polling relay over HTTP

Created: 2026-12-06. Status: **not chosen**. Debezium + Kafka was chosen
instead: [outbox-reader-debezium-kafka.md](outbox-reader-debezium-kafka.md).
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
API transaction ──► outbox table
                        │ relay worker in the API process
                        │ claims unpublished rows (FOR UPDATE SKIP LOCKED)
                        ▼
        POST /internal/schedules (S2S-authenticated, batch)
                        │
                        ▼
       notifications ingest transaction ──► 2xx ──► relay marks rows published
```

No new infrastructure, and no changes to the Kubernetes manifests in the
`homelab-infra` repository beyond new environment variables or secrets, if any.
The relay runs inside the API Deployment (currently `replicas: 1`) and calls
the existing in-cluster `notifications` Service. Delivery is at least once; the
receiver's version check makes duplicates harmless.

## Work

### 1. Outbox schema additions (API migration)

- `published_at TIMESTAMPTZ` (nullable), plus `attempt_count`,
  `next_attempt_at`, and `last_error` for retries with backoff.
- Partial index on unpublished rows ordered by creation, e.g.
  `(next_attempt_at, id) WHERE published_at IS NULL`.

### 2. Relay worker (API)

- Background goroutine started in `api/cmd/main.go`, stopped on shutdown.
  The API currently has no background workers or graceful shutdown; the
  notification service's `scheduling.Run` is the pattern to copy. Kubernetes
  sends SIGTERM on rollout, so shutdown must stop claiming and let in-flight
  sends finish or expire their leases.
- Every API replica runs a relay. With one replica today that is a single
  relay; `SKIP LOCKED` and leases keep it correct if the Deployment is scaled.
- Loop: in a short transaction, claim a batch of due rows with
  `FOR UPDATE SKIP LOCKED`; send them; on success set `published_at`; on
  failure increment `attempt_count`, set `last_error`, and push
  `next_attempt_at` out with backoff.
- Sending outside the claiming transaction needs a lease (claim token +
  `claimed_until`) so a crashed relay's rows are retried, the same pattern
  as notification deliveries. Alternatively hold the transaction open during the
  HTTP call, which is simpler but ties up a connection and row locks for the
  request's duration.
- **Ordering:** rows are claimed in `id` (uuidv7) order, which is insert order,
  not commit order, and concurrent relays or retries can reorder messages for
  the same event. Safe because of the receiver's version check, but a newer
  version may arrive before an older one, including a deleted snapshot before
  the create.
- Poison rows (permanently rejected, e.g. 4xx): stop retrying after N attempts
  and leave them flagged for inspection.

### 3. Service-to-service authentication

The notification service's JWT middleware requires `sub` to be a nonzero user
UUID (`notifications/internal/auth/auth_middleware.go`); tokens represent a
user. A relay call has no user. Needs a service identity: e.g. a distinct
audience/claim for service calls and a separate route group, or a service
subject accepted only on internal routes. Small, but a security-relevant
design decision.

### 4. Ingest endpoint (notification service)

- `POST /internal/schedules` accepting a batch of `ScheduleSnapshot`s.
- Respond 2xx once every snapshot is applied or skipped as stale. Return 4xx
  for malformed input (relay will not retry) and 5xx for transient failures
  (relay retries).
- Decide batch semantics: all-or-nothing in one transaction (simple; one bad
  snapshot fails the batch) or per-snapshot results.

### 5. Ingest logic (same in both options)

In one notification-service transaction per snapshot (or batch):

- Upsert the schedule only if the incoming version is newer:
  `INSERT ... ON CONFLICT (schedule_id) DO UPDATE ... WHERE
  notification_schedules.schedule_version < EXCLUDED.schedule_version`.
  Zero rows affected means stale or duplicate: skip.
- Replace recipients (delete + insert) and write the notification content.
  Decide whether the `notifications` row is updated in place or a new row is
  created per version.
- For a deleted snapshot, set `deleted = true` and the new version.
- Expand jobs for the changed schedule immediately (now → generation horizon),
  so a reminder due before the next hourly generation run is not missed.
- **Schema issue:** `notification_schedules` has `NOT NULL` `starts_at`,
  `reminder_offset_minutes`, and `notification_id`, so a deleted snapshot for a
  never-seen schedule cannot be stored. With this option that case is
  **expected** (reordering can deliver a delete before its create), so the
  tombstone must be stored or the late create would resurrect the event.
  Needs a migration (nullable columns with a `CHECK` that they are set unless
  `deleted`).

### 6. Outbox cleanup

Delete rows published more than N days ago, in the relay loop or a separate
periodic job.

## Testing

- API integration (real Postgres): relay claims only due unpublished rows;
  marks published on 2xx; retries with backoff on 5xx/network errors; stops on
  4xx; concurrent relays never send the same row twice in one lease; expired
  leases are reclaimed. Use an `httptest` server as notifications.
- Notification integration: ingest applies newer versions, ignores stale and
  duplicate ones, stores deleted snapshots for never-seen schedules, expands
  jobs immediately; endpoint rejects user tokens and malformed batches.
- End-to-end smoke test against the local Compose stack: create, update,
  delete an event and observe schedule state in the notifications database.

## Risks and operations

- If notifications is down, rows queue in the outbox and drain on recovery;
  nothing else to operate.
- Relay load is a polling query every interval even when idle (cheap with the
  partial index).
- More application code to own (leases, backoff, auth) than option A, but all
  in Go and SQL already used in the project.

## Effort (estimate)

About 1.5–3 days. If option A is adopted later, the relay, the
`published_at`/retry columns, the HTTP ingest endpoint, and the service-auth
changes are replaced (roughly half of this work). The ingest logic (section 5)
and its tests carry over.

## Portfolio value

Lease-based work claiming with `SKIP LOCKED`, retries with backoff, idempotent
receivers, service-to-service authentication. Overlaps with what the
notification delivery worker already demonstrates.
