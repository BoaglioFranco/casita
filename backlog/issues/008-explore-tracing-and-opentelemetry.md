---
id: ISSUE-008
status: open
priority: low
type: research
created: 2026-11-30
files:
  - api/internal/notifications/notification_service.go
  - notifications/internal/scheduling/schedule_service.go
---

# Explore distributed tracing with OpenTelemetry

## Problem

Reminder to explore tracing across the API and notification service, and correlating
`slog` records with trace IDs.

## Expected outcome

Understand Go instrumentation, HTTP trace-context propagation, and viewing traces.

## Acceptance criteria

- [ ] Try a small trace across the two services.
- [ ] Explore adding trace IDs to logs and tracing a scheduler cycle.
