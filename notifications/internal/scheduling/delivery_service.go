package scheduling

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type DeliveryService struct {
	store  *Store
	logger *slog.Logger
}

func NewDeliveryService(db *gorm.DB, logger *slog.Logger) *DeliveryService {
	return &DeliveryService{
		store:  NewStore(db),
		logger: logger.With("component", "deliveries"),
	}
}

func (service *DeliveryService) Run(ctx context.Context) {
}

func (service *DeliveryService) ClaimDeliveries(ctx context.Context) ([]Delivery, error) {
	claimedDeliveries := make([]Delivery, 0)
	err := service.store.WithTx(ctx, func(txStore *Store) error {
		deliveries, err := txStore.GetDeliveries(ctx)
		if err != nil {
			return err
		}
		if len(deliveries) == 0 {
			return nil
		}

		for i := range deliveries {
			del := &deliveries[i]
			del.AttemptCount += 1
			del.Status = DeliveryProcessing
			del.ClaimToken = new(uuid.New())
			del.ClaimedUntil = new(time.Now().Add(time.Second * 30))

			err = txStore.UpdateDelivery(ctx, *del)
			if err != nil {
				return err
			}
		}

		claimedDeliveries = deliveries
		return nil
	})
	if err != nil {
		return nil, err
	}
	return claimedDeliveries, nil
}
