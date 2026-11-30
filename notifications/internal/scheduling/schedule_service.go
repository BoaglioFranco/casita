package scheduling

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"gorm.io/gorm"
)

type ScheduleService struct {
	scheduleStore *ScheduleStore
	logger        *slog.Logger
}

func NewScheduleService(db *gorm.DB, logger *slog.Logger) *ScheduleService {
	return &ScheduleService{
		scheduleStore: NewScheduleStore(db),
		logger:        logger.With("component", "scheduler"),
	}
}

func (service *ScheduleService) populateOccurrences(ctx context.Context) error {
	startDate := time.Now()
	endDate := startDate.Add(time.Hour * 24 * 7)

	schedules, err := service.scheduleStore.GetSchedulesByDate(ctx, startDate, endDate)
	if err != nil {
		return err
	}
	occurrences := make([]Occurrence, 0)
	for _, s := range schedules {
		schOcc, err := s.Expand(startDate, endDate)
		if err != nil {
			return err
		}

		occurrences = slices.Concat(occurrences, schOcc)
	}
	if len(occurrences) > 0 {
		err = service.scheduleStore.SaveOccurrences(ctx, occurrences...)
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
		if err := service.populateOccurrences(ctx); err != nil {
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
