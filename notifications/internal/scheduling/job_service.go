package scheduling

import (
	"context"
	"errors"
	"log/slog"

	"gorm.io/gorm"
)

type JobService struct {
	jobStore *JobStore
	logger   *slog.Logger
}

func NewJobService(db *gorm.DB, logger *slog.Logger) *JobService {
	return &JobService{
		jobStore: NewJobStore(db),
		logger:   logger.With("component", "jobs"),
	}
}

func (service *JobService) Run(ctx context.Context) {
}

func (service *JobService) populateDeliveries(ctx context.Context) error {
	return errors.New("populateDeliveries is not implemented")
}
