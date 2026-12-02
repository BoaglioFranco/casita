package scheduling

import (
	"context"
	"log/slog"
	"sync"

	"gorm.io/gorm"
)

// Run starts both workers and waits for them to stop when ctx is canceled.
func Run(ctx context.Context, db *gorm.DB, logger *slog.Logger) {
	scheduleService := NewScheduleService(db, logger)
	jobService := NewJobService(db, logger)

	var workers sync.WaitGroup
	workers.Add(2)

	go func() {
		defer workers.Done()
		scheduleService.Run(ctx)
	}()

	go func() {
		defer workers.Done()
		jobService.Run(ctx)
	}()

	workers.Wait()
}
