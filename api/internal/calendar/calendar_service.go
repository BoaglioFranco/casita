package calendar

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/BoaglioFranco/casita/api/internal/database"
	"github.com/BoaglioFranco/casita/api/internal/outbox"
	"github.com/BoaglioFranco/casita/api/internal/utils"
	"github.com/teambition/rrule-go"
)

const defaultNotificationOffsetMinutes = 10

func NewCalendarService(db *database.Database) *CalendarService {
	return &CalendarService{
		db:            db,
		calendarStore: NewCalendarStore(db),
	}
}

func (service *CalendarService) withTx(
	ctx context.Context,
	fn func(txCalendarStore *CalendarStore, txOutboxStore *outbox.OutboxStore) error,
) error {
	return service.db.WithTx(ctx, func(tx database.Executor) error {
		return fn(NewCalendarStore(tx), outbox.NewOutboxStore(tx))
	})
}

func (service *CalendarService) CreateEvent(ctx context.Context, params CreateEventParams) error {
	if err := validateRecurrenceRule(params.RecurrenceRule); err != nil {
		return err
	}

	offset := defaultNotificationOffsetMinutes
	if params.NotificationOffsetMinutes != nil {
		offset = *params.NotificationOffsetMinutes
	}

	err := service.withTx(
		ctx,
		func(txCalendarStore *CalendarStore, txOutboxStore *outbox.OutboxStore) error {
			event, err := txCalendarStore.InsertEvent(ctx, InsertEventParams{
				HouseholdID:               params.HouseholdID,
				CreatedByUserID:           params.CreatedByUserID,
				Name:                      params.Name,
				Description:               params.Description,
				StartsAt:                  params.StartsAt,
				DurationMinutes:           params.DurationMinutes,
				NotificationOffsetMinutes: offset,
				RecurrenceRule:            params.RecurrenceRule,
			})
			if err != nil {
				return err
			}
			recipients, err := txCalendarStore.GetEventRecipients(ctx, event.ID)
			if err != nil {
				return err
			}
			snapshot := eventToSnapshot(event, recipients)
			err = txOutboxStore.InsertMessage(ctx, snapshot.toOutboxMessage())
			return err
		},
	)

	return err
}

func (service *CalendarService) UpdateEvent(ctx context.Context, params UpdateEventParams) error {
	if err := validateRecurrenceRule(params.RecurrenceRule); err != nil {
		return err
	}

	offset := defaultNotificationOffsetMinutes
	if params.NotificationOffsetMinutes != nil {
		offset = *params.NotificationOffsetMinutes
	}

	err := service.withTx(
		ctx,
		func(txCalendarStore *CalendarStore, txOutboxStore *outbox.OutboxStore) error {
			event, err := txCalendarStore.UpdateEvent(ctx, UpdateEventStoreParams{
				HouseholdID:               params.HouseholdID,
				EventID:                   params.EventID,
				Name:                      params.Name,
				Description:               params.Description,
				StartsAt:                  params.StartsAt,
				DurationMinutes:           params.DurationMinutes,
				NotificationOffsetMinutes: offset,
				RecurrenceRule:            params.RecurrenceRule,
			})
			if err != nil {
				return err
			}
			recipients, err := txCalendarStore.GetEventRecipients(ctx, event.ID)
			if err != nil {
				return err
			}
			snapshot := eventToSnapshot(event, recipients)
			err = txOutboxStore.InsertMessage(ctx, snapshot.toOutboxMessage())
			return err
		},
	)

	return err
}

func (service *CalendarService) DeleteEvent(ctx context.Context, params DeleteEventParams) error {
	return service.withTx(
		ctx,
		func(txCalendarStore *CalendarStore, txOutboxStore *outbox.OutboxStore) error {
			version, err := txCalendarStore.DeleteEvent(ctx, params)
			if err != nil {
				return err
			}
			snapshot := deletedSnapshot(params.EventID, version)
			return txOutboxStore.InsertMessage(ctx, snapshot.toOutboxMessage())
		},
	)
}

func validateRecurrenceRule(rule *string) error {
	if rule == nil {
		return nil
	}
	if _, err := rrule.StrToRRule(*rule); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidRecurrenceRule, err)
	}
	return nil
}

func (service *CalendarService) GenerateEventTimeline(
	events []CalendarEvent,
	from time.Time,
	to time.Time,
) (occurrences []CalendarOccurrence, err error) {
	isRecurring := func(e CalendarEvent) bool {
		return e.RecurrenceRule != nil && *e.RecurrenceRule != ""
	}
	recurringEvents, oneTimeEvents := utils.Partition(events, isRecurring)

	// Transform these to actual RRULEs
	// Generate occurrences for each rrule (within the timeframe)
	occurrences = make([]CalendarOccurrence, 0)
	for _, e := range recurringEvents {
		rule, err := rrule.StrToRRule(*e.RecurrenceRule)
		if err != nil {
			return nil, err
		}
		rule.DTStart(e.StartsAt.UTC())
		occurrenceDates := rule.Between(from, to, true)
		for _, d := range occurrenceDates {
			o := CalendarOccurrence{
				Event:    e,
				StartsAt: d,
				EndsAt:   d.Add(time.Minute * time.Duration(*e.DurationMinutes)),
			}
			occurrences = append(occurrences, o)
		}
	}

	for _, e := range oneTimeEvents {
		o := CalendarOccurrence{
			Event:    e,
			StartsAt: e.StartsAt,
			EndsAt:   e.StartsAt.Add(time.Minute * time.Duration(*e.DurationMinutes)),
		}
		occurrences = append(occurrences, o)
	}

	slices.SortFunc(occurrences, func(a CalendarOccurrence, b CalendarOccurrence) int {
		return a.StartsAt.Compare(b.StartsAt)
	})

	return occurrences, nil
}
