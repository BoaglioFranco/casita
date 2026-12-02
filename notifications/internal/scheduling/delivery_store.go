package scheduling

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (store *Store) SaveDeliveries(ctx context.Context, deliveries ...Delivery) error {
	err := gorm.G[Delivery](
		store.db,
		clause.OnConflict{DoNothing: true},
	).CreateInBatches(ctx, &deliveries, 100)

	return err
}

func (store *Store) GetDeliveries(ctx context.Context) ([]Delivery, error) {
	now := time.Now()
	deliveries, err := gorm.G[Delivery](
		store.db,
		clause.Locking{
			Strength: clause.LockingStrengthUpdate,
			Options:  clause.LockingOptionsSkipLocked,
		},
	).
		Preload("PushSubscription", nil).
		Preload("Job.Schedule.Notification", nil).
		Where(`(
			(status = ? AND next_attempt_at <= ?)
			OR (status = ? AND claimed_until <= ?)
		)`, DeliveryPending, now, DeliveryProcessing, now).
		Order("next_attempt_at ASC").
		Order("job_id ASC").
		Order("push_subscription_id ASC").
		Limit(5).
		Find(ctx)
	if err != nil {
		return nil, err
	}
	return deliveries, nil
}

func (store *Store) UpdateDelivery(ctx context.Context, delivery Delivery) error {
	rows, err := gorm.G[Delivery](store.db).
		Where("job_id = ? AND push_subscription_id = ?", delivery.JobID, delivery.PushSubscriptionID).
		Select(
			"status",
			"attempt_count",
			"next_attempt_at",
			"last_error",
			"claim_token",
			"claimed_until",
		).
		Updates(ctx, delivery)
	if err != nil {
		return err
	}
	if rows != 1 {
		return fmt.Errorf("expected to update one delivery, updated %d", rows)
	}
	return nil
}
