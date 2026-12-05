package outbox

import "github.com/google/uuid"

type AggregateType string

type EventType string

type InsertMessageParams struct {
	AggregateType AggregateType
	AggregateID   uuid.UUID
	EventType     EventType
	Payload       any
}
