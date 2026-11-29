package schedules

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type ScheduleStore struct {
	db *gorm.DB
}

func NewScheduleStore(db *gorm.DB) *ScheduleStore {
	return &ScheduleStore{db: db}
}

func (store *ScheduleStore) GetSchedulesByDate(ctx context.Context, lowerLimit, upperLimit time.Time) ([]Schedule, error) {
	schedules, err := gorm.G[Schedule](store.db).
		Where("deleted = ?", false).
		Where(`(recurrence_rule IS NOT NULL OR (
			starts_at - reminder_offset_minutes * INTERVAL '1 minute' >= ?
			AND starts_at - reminder_offset_minutes * INTERVAL '1 minute' < ?
		))`, lowerLimit, upperLimit).
		Find(ctx)

	if err != nil {
		return nil, err
	}
	return schedules, nil
}

func (store *ScheduleStore) SaveOccurrences(ctx context.Context, occurrences ...Occurrence) error {
	jobs := make([]NotificationJob, len(occurrences))
	for i, occurrence := range occurrences {
		jobs[i] = NotificationJob{
			ScheduleID:      occurrence.ScheduleID,
			ScheduleVersion: occurrence.ScheduleVersion,
			RunsAt:          occurrence.RunsAt,
		}
	}

	err := gorm.G[NotificationJob](store.db, clause.OnConflict{DoNothing: true}).CreateInBatches(ctx, &jobs, 200)
	if err != nil {
		return err
	}
	return nil
}
