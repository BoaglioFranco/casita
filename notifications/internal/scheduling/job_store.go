package scheduling

import (
	"context"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (store *Store) GetDueJobs(ctx context.Context, limit int) ([]Job, error) {
	jobs, err := gorm.G[Job](store.db, clause.Locking{
		Strength: clause.LockingStrengthUpdate,
		Options:  clause.LockingOptionsSkipLocked,
	}).
		Preload("Schedule.Recipients.PushSubscriptions", nil).
		Where("status = ?", JobPending).
		Where("runs_at <= ?", time.Now()).
		Order("runs_at ASC").
		Order("id ASC").
		Limit(limit).
		Find(ctx)

	if err != nil {
		return nil, err
	}
	return jobs, nil
}

func (store *Store) SaveJobs(ctx context.Context, jobs ...Job) error {
	err := gorm.G[Job](
		store.db,
		clause.OnConflict{DoNothing: true},
	).CreateInBatches(ctx, &jobs, 200)

	return err
}

func (store *Store) UpdateJobStatus(
	ctx context.Context,
	startingStatus JobStatus,
	desiredStatus JobStatus,
	jobIDs ...uuid.UUID,
) error {
	_, err := gorm.G[Job](
		store.db,
	).Where("id IN ?", jobIDs).
		Where("status = ?", startingStatus).
		Update(ctx, "status", desiredStatus)

	return err
}
