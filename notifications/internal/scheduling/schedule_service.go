package scheduling

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"gorm.io/gorm"
)

const (
	jobGenerationHorizon = 7 * 24 * time.Hour
	// Must be shorter than jobGenerationHorizon, or reminders near the end
	// of one window are generated too late.
	jobGenerationInterval = time.Hour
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
	endDate := startDate.Add(jobGenerationHorizon)

	schedules, err := service.store.GetSchedulesByDate(ctx, startDate, endDate)
	if err != nil {
		return err
	}
	jobs := make([]Job, 0)
	var jobErrors []error
	for _, schedule := range schedules {
		scheduleJobs, err := schedule.Expand(startDate, endDate)
		if err != nil {
			jobErrors = append(jobErrors, fmt.Errorf(
				"expand schedule %s: %w", schedule.ScheduleID, err,
			))
			continue
		}

		jobs = slices.Concat(jobs, scheduleJobs)
	}
	if len(jobs) > 0 {
		if err := service.store.SaveJobs(ctx, jobs...); err != nil {
			jobErrors = append(jobErrors, fmt.Errorf("save jobs: %w", err))
		}
	}

	return errors.Join(jobErrors...)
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
		case <-time.After(jobGenerationInterval):
		}
	}
}

func (service *ScheduleService) ProcessSchedule(ctx context.Context, sch Schedule) error {
	return service.store.WithTx(ctx, func(txStore *Store) error {
		storedSch, err := txStore.GetScheduleForUpdate(ctx, sch.ScheduleID)
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		found := err == nil
		if found && sch.ScheduleVersion <= storedSch.ScheduleVersion {
			return nil
		}
		if sch.Deleted {
			if !found {
				return nil
			}
			return txStore.MarkScheduleDeleted(ctx, sch.ScheduleID, sch.ScheduleVersion)
		}
		sch.Notification.ID = storedSch.NotificationID
		notification, err := txStore.UpsertNotification(ctx, sch.Notification)
		if err != nil {
			return err
		}
		sch.NotificationID = notification.ID
		rowsAffected, err := txStore.UpsertSchedule(ctx, sch)
		if err != nil {
			return err
		}
		if rowsAffected != 1 {
			return nil
		}
		err = txStore.UpdateScheduleRecipients(ctx, sch.ScheduleID, sch.Recipients)
		if err != nil {
			return err
		}
		if !sch.Deleted {
			now := time.Now()
			jobs, err := sch.Expand(now, now.Add(jobGenerationHorizon))
			if err != nil {
				return err
			}
			err = txStore.SaveJobs(ctx, jobs...)
			if err != nil {
				return err
			}
		}
		return nil
	})
}
