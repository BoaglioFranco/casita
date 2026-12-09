package scheduling

import (
	"context"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (store *Store) GetSchedulesByDate(
	ctx context.Context,
	lowerLimit, upperLimit time.Time,
) ([]Schedule, error) {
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

func (store *Store) UpsertSchedule(ctx context.Context, schedule Schedule) (int, error) {
	res := gorm.WithResult()
	err := gorm.G[Schedule](store.db, clause.OnConflict{
		Columns: []clause.Column{{Name: "schedule_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"schedule_version",
			"deleted",
			"starts_at",
			"recurrence_rule",
			"reminder_offset_minutes",
			"notification_id",
		}),
		Where: clause.Where{Exprs: []clause.Expression{
			gorm.Expr("notification_schedules.schedule_version < EXCLUDED.schedule_version"),
		}},
	}, res).
		Omit(clause.Associations).
		Create(ctx, &schedule)
	return int(res.RowsAffected), err
}

func (store *Store) UpdateScheduleRecipients(
	ctx context.Context,
	scheduleID uuid.UUID,
	recipients []ScheduleRecipient,
) error {
	db := gorm.G[ScheduleRecipient](store.db)
	_, err := db.Where("schedule_id = ?", scheduleID).Delete(ctx)
	if err != nil || len(recipients) == 0 {
		return err
	}
	err = db.CreateInBatches(ctx, &recipients, 100)
	return err
}

func (store *Store) GetScheduleForUpdate(
	ctx context.Context,
	scheduleID uuid.UUID,
) (Schedule, error) {
	return gorm.G[Schedule](store.db, clause.Locking{
		Strength: clause.LockingStrengthUpdate,
	}).Where("schedule_id = ?", scheduleID).First(ctx)
}

func (store *Store) UpsertNotification(
	ctx context.Context,
	notification Notification,
) (Notification, error) {
	err := gorm.G[Notification](
		store.db,
		clause.OnConflict{
			Columns:   []clause.Column{{Name: "id"}},
			DoUpdates: clause.AssignmentColumns([]string{"title", "body", "icon"}),
		},
	).Create(ctx, &notification)
	return notification, err
}

func (store *Store) MarkScheduleDeleted(
	ctx context.Context,
	scheduleID uuid.UUID,
	scheduleVersion int,
) error {
	_, err := gorm.G[Schedule](store.db).
		Where("schedule_id = ?", scheduleID).
		Set(clause.Assignments(map[string]any{
			"deleted":          true,
			"schedule_version": scheduleVersion,
		})).
		Update(ctx)
	return err
}
