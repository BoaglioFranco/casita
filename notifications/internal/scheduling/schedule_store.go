package scheduling

import (
	"context"
	"time"

	"gorm.io/gorm"
)

func (store *Store) GetSchedulesByDate(ctx context.Context, lowerLimit, upperLimit time.Time) ([]Schedule, error) {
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
