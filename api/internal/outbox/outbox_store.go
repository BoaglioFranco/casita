package outbox

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/BoaglioFranco/casita/api/internal/database"
)

type OutboxStore struct{}

func NewOutboxStore() *OutboxStore {
	return &OutboxStore{}
}

// InsertMessageTx must run in the same transaction as the domain change it
// describes; there is deliberately no non-transactional variant.
func (store *OutboxStore) InsertMessageTx(ctx context.Context, tx database.Executor, params InsertMessageParams) error {
	payload, err := json.Marshal(params.Payload)
	if err != nil {
		return fmt.Errorf("marshal outbox payload: %w", err)
	}

	query := `
		INSERT INTO outbox (aggregate_type, aggregate_id, event_type, payload)
		    VALUES ($1, $2, $3, $4)`
	_, err = tx.ExecContext(ctx, query, params.AggregateType, params.AggregateID, params.EventType, string(payload))
	if err != nil {
		return fmt.Errorf("insert outbox message: %w", err)
	}

	return nil
}
