package scheduling

import (
	"context"
	"log/slog"
	"sync"

	"github.com/BoaglioFranco/casita/notifications/internal/subscriptions"
	"gorm.io/gorm"
)

// Run starts all workers and waits for them to stop when ctx is canceled.
func Run(ctx context.Context, db *gorm.DB, logger *slog.Logger, sender *subscriptions.NotificationService) {
	scheduleService := NewScheduleService(db, logger)
	jobService := NewJobService(db, logger)
	deliveryService := NewDeliveryService(db, logger, sender)

	var workers sync.WaitGroup
	workers.Add(3)

	go func() {
		defer workers.Done()
		scheduleService.Run(ctx)
	}()

	go func() {
		defer workers.Done()
		jobService.Run(ctx)
	}()

	go func() {
		defer workers.Done()
		deliveryService.Run(ctx)
	}()
	workers.Wait()
}
