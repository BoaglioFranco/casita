package activity

import (
	"context"
	"fmt"

	"github.com/BoaglioFranco/casita/api/internal/database"
)

type ActivityStore struct {
	db database.Executor
}

func NewActivityStore(db database.Executor) *ActivityStore {
	return &ActivityStore{
		db: db,
	}
}

func (store *ActivityStore) RecordActivity(ctx context.Context, params RecordActivityParams) error {
	query := `
		INSERT INTO activity_events (event_type, household_id, list_id, actor_user_id, item_id, item_name_snapshot)
		    VALUES ($1, $2, $3, $4, $5, $6)`
	_, err := store.db.ExecContext(ctx, query, params.EventType, params.HouseholdID, params.ListID, params.ActorUserID, params.ItemID, params.ItemNameSnapshot)
	if err != nil {
		return fmt.Errorf("failed to record activity %w", err)
	}

	return nil
}
