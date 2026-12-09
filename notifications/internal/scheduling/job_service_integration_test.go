package scheduling

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestPopulateDeliveriesReportsFullBatches(t *testing.T) {
	db := deliveryTestDB(t)
	ctx := context.Background()
	scheduleService := NewScheduleService(db, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	schedule := testSchedule(uuid.New(), 1, "Due", uuid.New())
	if err := scheduleService.ProcessSchedule(ctx, schedule); err != nil {
		t.Fatal(err)
	}

	dueJobs := jobBatchSize + 1
	jobs := make([]Job, dueJobs)
	for i := range jobs {
		jobs[i] = Job{
			ScheduleID:      schedule.ScheduleID,
			ScheduleVersion: 1,
			RunsAt:          time.Now().Add(-time.Duration(i+1) * time.Minute),
			Status:          JobPending,
		}
	}
	if err := NewStore(db).SaveJobs(ctx, jobs...); err != nil {
		t.Fatal(err)
	}

	jobService := NewJobService(db, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	for _, want := range []int{jobBatchSize, 1, 0} {
		got, err := jobService.populateDeliveries(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("populateDeliveries processed %d jobs, want %d", got, want)
		}
	}
}
