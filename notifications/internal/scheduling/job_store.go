package scheduling

import (
	"context"

	"gorm.io/gorm"
)

type JobStore struct {
	db *gorm.DB
}

func NewJobStore(db *gorm.DB) *JobStore {
	return &JobStore{db: db}
}

func (store *JobStore) ExpandDueJobs(ctx context.Context) error {
	store.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return nil
	})
	return nil
}
