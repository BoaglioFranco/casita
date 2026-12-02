package scheduling

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"gorm.io/gorm"
)

type ScheduleService struct {
	store  *Store
	logger *slog.Logger
}

func NewScheduleService(db *gorm.DB, logger *slog.Logger) *ScheduleService {
	return &ScheduleService{
		store:  NewStore(db),
		logger: logger.With("component", "scheduler"),
	}
}

func (service *ScheduleService) populateJobs(ctx context.Context) error {
	startDate := time.Now()
	endDate := startDate.Add(time.Hour * 24 * 7)

	schedules, err := service.store.GetSchedulesByDate(ctx, startDate, endDate)
	if err != nil {
		return err
	}
	jobs := make([]Job, 0)
	for _, s := range schedules {
		scheduleJobs, err := s.Expand(startDate, endDate)
		if err != nil {
			return err
		}

		jobs = slices.Concat(jobs, scheduleJobs)
	}
	if len(jobs) > 0 {
		err = service.store.SaveJobs(ctx, jobs...)
		if err != nil {
			return err
		}
	}

	return nil
}

func (service *ScheduleService) Run(ctx context.Context) {
	service.logger.InfoContext(ctx, "scheduler started")
	defer service.logger.InfoContext(ctx, "scheduler stopped")

	for {
		if ctx.Err() != nil {
			return
		}
		if err := service.populateJobs(ctx); err != nil {
			if ctx.Err() != nil {
				return
			}
			service.logger.ErrorContext(ctx, "schedule population failed", "error", err)
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Hour):
		}
	}
}
