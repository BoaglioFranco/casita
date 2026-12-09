package consumer

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/BoaglioFranco/casita/notifications/internal/database"
	"github.com/BoaglioFranco/casita/notifications/internal/scheduling"
	"github.com/twmb/franz-go/pkg/kgo"
)

const (
	retryInitialDelay = time.Second
	retryMaxDelay     = 30 * time.Second
	// Bounds retries of errors classified as transient, so a misclassified
	// permanent error cannot block its partition forever.
	retryMaxDuration = 10 * time.Minute
)

type ScheduleProcessor interface {
	ProcessSchedule(ctx context.Context, sch scheduling.Schedule) error
}

func Run(
	ctx context.Context,
	brokers []string,
	logger *slog.Logger,
	processor ScheduleProcessor,
) {
	logger = logger.With("component", "consumer")

	cl, err := kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.ConsumerGroup("notifications"),
		kgo.ConsumeTopics("casita.calendar_event"),
		kgo.AutoCommitMarks(),
	)
	if err != nil {
		panic(err)
	}
	defer cl.Close()

	for {
		fetches := cl.PollFetches(ctx)
		if fetches.IsClientClosed() || ctx.Err() != nil {
			return
		}
		for _, fetchErr := range fetches.Errors() {
			logger.ErrorContext(ctx, "fetch failed",
				"topic", fetchErr.Topic,
				"partition", fetchErr.Partition,
				"error", fetchErr.Err,
			)
		}
		iter := fetches.RecordIter()
		for !iter.Done() {
			record := iter.Next()
			recordLogger := logger.With(
				"topic", record.Topic,
				"partition", record.Partition,
				"offset", record.Offset,
			)

			var snapshot scheduleSnapshot
			err := json.Unmarshal(record.Value, &snapshot)
			if err == nil {
				err = snapshot.validate()
			}
			if err != nil {
				recordLogger.ErrorContext(ctx, "skipping invalid record", "error", err)
				cl.MarkCommitRecords(record)
				continue
			}

			recordLogger = recordLogger.With(
				"schedule_id", snapshot.ScheduleID,
				"version", snapshot.Version,
			)
			err = processWithRetry(ctx, recordLogger, processor, snapshot.ToSchedule())
			if err != nil && ctx.Err() != nil {
				// Shutting down: leave the record unmarked so it is redelivered.
				return
			}
			if err != nil {
				recordLogger.ErrorContext(ctx, "skipping record after failed processing", "error", err)
			}
			cl.MarkCommitRecords(record)
		}
	}
}

// processWithRetry retries transient failures on the same record, because an
// unmarked record is not redelivered until a restart or rebalance, and
// marking a later record of the partition would commit past it.
func processWithRetry(
	ctx context.Context,
	logger *slog.Logger,
	processor ScheduleProcessor,
	schedule scheduling.Schedule,
) error {
	delay := retryInitialDelay
	giveUpAt := time.Now().Add(retryMaxDuration)
	for {
		err := processor.ProcessSchedule(ctx, schedule)
		if err == nil || ctx.Err() != nil || !database.IsTransient(err) || time.Now().After(giveUpAt) {
			return err
		}

		logger.WarnContext(ctx, "schedule processing failed, retrying", "retry_in", delay, "error", err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
		delay = min(delay*2, retryMaxDelay)
	}
}
