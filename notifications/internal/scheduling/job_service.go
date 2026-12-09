package scheduling

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	jobPollInterval = 30 * time.Second
	jobBatchSize    = 100
)

type JobService struct {
	store  *Store
	logger *slog.Logger
}

func NewJobService(db *gorm.DB, logger *slog.Logger) *JobService {
	return &JobService{
		store:  NewStore(db),
		logger: logger.With("component", "jobs"),
	}
}

func (service *JobService) Run(ctx context.Context) {
	service.logger.InfoContext(ctx, "job worker started")
	defer service.logger.InfoContext(ctx, "job worker stopped")

	for {
		if ctx.Err() != nil {
			return
		}
		jobsProcessed, err := service.populateDeliveries(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			service.logger.ErrorContext(ctx, "delivery population failed", "error", err)
		}

		// A full batch means more jobs may be due, so poll again immediately.
		if jobsProcessed == jobBatchSize {
			continue
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(jobPollInterval):
		}
	}
}

// populateDeliveries reports how many due jobs it expanded or cancelled.
func (service *JobService) populateDeliveries(ctx context.Context) (int, error) {
	jobsProcessed := 0
	err := service.store.WithTx(ctx, func(txStore *Store) error {
		jobs, err := txStore.GetDueJobs(ctx, jobBatchSize)
		if err != nil {
			return err
		}
		if len(jobs) == 0 {
			return nil
		}
		jobsProcessed = len(jobs)

		deliveries := make([]Delivery, 0)
		updatedIDs := make([]uuid.UUID, 0)
		cancelledIDs := make([]uuid.UUID, 0)
		for _, j := range jobs {

			if j.Schedule.Deleted == true || j.ScheduleVersion != j.Schedule.ScheduleVersion {
				cancelledIDs = append(cancelledIDs, j.ID)
				continue
			}

			updatedIDs = append(updatedIDs, j.ID)
			recipients := j.Schedule.Recipients
			for _, r := range recipients {
				for _, sub := range r.PushSubscriptions {

					d := Delivery{
						JobID:              j.ID,
						PushSubscriptionID: sub.ID,
						Status:             DeliveryPending,
					}
					deliveries = append(deliveries, d)
				}
			}
		}

		if len(deliveries) > 0 {
			err = txStore.SaveDeliveries(ctx, deliveries...)
			if err != nil {
				return err
			}
		}

		err = txStore.UpdateJobStatus(ctx, JobPending, JobCancelled, cancelledIDs...)
		if err != nil {
			return err
		}

		err = txStore.UpdateJobStatus(ctx, JobPending, JobExpanded, updatedIDs...)
		if err != nil {
			return err
		}

		return nil
	})
	if err != nil {
		return 0, err
	}
	return jobsProcessed, nil
}
