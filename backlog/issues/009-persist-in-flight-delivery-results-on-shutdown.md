---
id: ISSUE-009
status: open
priority: low
type: bug
created: 2026-12-04
files:
  - notifications/internal/scheduling/delivery_service.go
  - notifications/cmd/main.go
  - compose.yml
---

# Persist in-flight delivery results on shutdown

## Problem

When the notifications service shuts down while a push send is in flight, the
send is aborted and its result is never stored. If the push provider had
already accepted the push, the delivery is reclaimed after its lease expires
and sent again, so the user receives a duplicate notification.

Nothing is lost: the 30-second claim lease guarantees the delivery is retried.
The impact is an occasional duplicate (or a delayed) notification on deploys or
restarts. The risk grows with traffic and deploy frequency.

## Evidence

In `DeliveryService.processDelivery`
(`notifications/internal/scheduling/delivery_service.go`):

- Line 111: the send context is derived from the worker `ctx`, which is
  cancelled on SIGTERM, so shutdown aborts in-flight HTTP requests.
- Lines 115-117: `if ctx.Err() != nil { return ctx.Err() }` discards the send
  result, including a successful one.
- The result write (`store.WithTx(ctx, ...)`) also uses the cancelled `ctx`.

Outcomes when shutdown lands mid-send:

| Abort timing | Result |
|---|---|
| Before the provider received the push | Retried after the lease expires (correct, delayed) |
| After the provider accepted, before the response | Duplicate push |
| After the response, before the write | Duplicate push |

Simply removing the `ctx.Err()` check is not enough. The cancelled send would
return `context.Canceled`, which `retryableDeliveryError` does not recognise, so
the delivery would be marked `failed` permanently.

## Expected outcome

Cancelling the worker context stops claiming new deliveries, but every
delivery that has already been claimed finishes its send and its result write,
each with its own timeout.

Proposed approach:

- In `processDelivery`, create `context.WithoutCancel(ctx)` and derive the send
  context (existing deadline, capped before lease expiry) and a short write
  timeout from it.
- Remove the post-send `ctx.Err()` early return.
- The `DeliveryService.Run` loop checks `ctx` before claiming each batch.
  `processDeliveries` already waits for the whole batch.

## Acceptance criteria

- [ ] A send that completes during shutdown has its outcome (sent, pending or
      failed) persisted.
- [ ] No delivery is marked `failed` because of shutdown cancellation.
- [ ] No new batch is claimed after the context is cancelled.
- [ ] The worst-case shutdown wait (send timeout plus write timeout) fits within
      the scheduler wait in `main.go` and the container stop grace period.
- [ ] An integration test covers cancelling the context during a send and
      checks that the result is persisted.
- [ ] Existing scheduling tests pass.

## Notes

- Shutdown time budget: `main.go` waits 10s for the scheduler before
  `os.Exit(1)` (line 117 and line 128). `compose.yml` sets no
  `stop_grace_period`, so Docker sends SIGKILL after its 10s default.
  `deliverySendTimeout` is currently 20s (line 22). Preferred option: lower the
  send timeout to about 5s with a write timeout of about 3s. The alternative,
  raising both `stop_grace_period` and the `main.go` wait, slows every deploy
  and needs the two settings kept in sync.
- Best handled together with implementing `DeliveryService.Run`, which is still
  empty and not wired into `scheduling.Run`.
- Out of scope: hard kills and crashes between the provider accepting a push
  and the write still cause duplicates. Delivery is at-least-once by design.
