package schedules

import (
	"context"
	"slices"
	"time"

	"gorm.io/gorm"
)

type ScheduleService struct {
	scheduleStore *ScheduleStore
}

func NewScheduleService(db *gorm.DB) *ScheduleService {
	return &ScheduleService{scheduleStore: NewScheduleStore(db)}
}

func (service *ScheduleService) PopulateOccurrences(ctx context.Context) error {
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
