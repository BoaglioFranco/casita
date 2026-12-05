package outbox

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/BoaglioFranco/casita/api/internal/database"
)

type OutboxStore struct {
	db database.Executor
}

func NewOutboxStore(db database.Executor) *OutboxStore {
	return &OutboxStore{db: db}
}

// InsertMessage must use a store bound to the same transaction as the domain
// change the message describes.
func (store *OutboxStore) InsertMessage(ctx context.Context, params InsertMessageParams) error {
	payload, err := json.Marshal(params.Payload)
	if err != nil {
		return fmt.Errorf("marshal outbox payload: %w", err)
	}

	query := `
		INSERT INTO outbox (aggregate_type, aggregate_id, event_type, payload)
		    VALUES ($1, $2, $3, $4)`
	_, err = store.db.ExecContext(ctx, query, params.AggregateType, params.AggregateID, params.EventType, string(payload))
	if err != nil {
		return fmt.Errorf("insert outbox message: %w", err)
	}

	return nil
}
