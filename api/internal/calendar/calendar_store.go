package calendar

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/BoaglioFranco/casita/api/internal/database"
	"github.com/google/uuid"
)

const calendarEventColumns = `
	id,
	household_id,
	created_by_user_id,
	name,
	description,
	starts_at,
	duration_minutes,
	notification_offset_minutes,
	recurrence_rule,
	version,
	created_at,
	updated_at`

type CalendarStore struct {
	db database.Executor
}

func NewCalendarStore(db database.Executor) *CalendarStore {
	return &CalendarStore{db: db}
}

func (store *CalendarStore) InsertEvent(
	ctx context.Context,
	params InsertEventParams,
) (CalendarEvent, error) {
	query := `
		INSERT INTO calendar_events (household_id, created_by_user_id, name, description, starts_at, duration_minutes, recurrence_rule, notification_offset_minutes)
		    VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING` + calendarEventColumns

	var event CalendarEvent
	err := store.db.GetContext(ctx, &event, query,
		params.HouseholdID,
		params.CreatedByUserID,
		params.Name,
		params.Description,
		params.StartsAt.UTC(),
		params.DurationMinutes,
		params.RecurrenceRule,
		params.NotificationOffsetMinutes,
	)
	if err != nil {
		return CalendarEvent{}, fmt.Errorf("unable to insert calendar event: %w", err)
	}

	return event, nil
}

func (store *CalendarStore) UpdateEvent(ctx context.Context, params UpdateEventStoreParams) (CalendarEvent, error) {
	query := `
		UPDATE calendar_events
		SET name = $1, description = $2, starts_at = $3,
		    duration_minutes = $4, notification_offset_minutes = $5,
		    recurrence_rule = $6, updated_at = CURRENT_TIMESTAMP,
		    version = version + 1
		WHERE id = $7 AND household_id = $8
		RETURNING` + calendarEventColumns

	var event CalendarEvent
	err := store.db.GetContext(ctx, &event, query,
		params.Name,
		params.Description,
		params.StartsAt.UTC(),
		params.DurationMinutes,
		params.NotificationOffsetMinutes,
		params.RecurrenceRule,
		params.EventID,
		params.HouseholdID,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return CalendarEvent{}, ErrEventNotFound
	}
	if err != nil {
		return CalendarEvent{}, fmt.Errorf("unable to update calendar event: %w", err)
	}

	return event, nil
}

func (store *CalendarStore) DeleteEvent(
	ctx context.Context,
	params DeleteEventParams,
) (int, error) {
	query := `
		DELETE FROM calendar_events
		WHERE id = $1
		    AND household_id = $2
		RETURNING
		    version`

	var version int
	err := store.db.GetContext(ctx, &version, query, params.EventID, params.HouseholdID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrEventNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("unable to delete calendar event: %w", err)
	}

	return version, nil
}

// GetEventRecipients returns every member of the event's household for now;
// per-event notification settings are not applied yet. The event row must
// exist, so call it after insert or update within the same transaction.
func (store *CalendarStore) GetEventRecipients(ctx context.Context, eventID uuid.UUID) ([]uuid.UUID, error) {
	recipients := make([]uuid.UUID, 0)
	query := `
		SELECT u.id
		FROM users u
		JOIN calendar_events e ON e.household_id = u.household_id
		WHERE e.id = $1`
	if err := store.db.SelectContext(ctx, &recipients, query, eventID); err != nil {
		return nil, fmt.Errorf("unable to retrieve event recipients: %w", err)
	}
	return recipients, nil
}

func (store *CalendarStore) GetEvents(
	ctx context.Context,
	params GetEventsParams,
) ([]CalendarEvent, error) {
	query := `
		SELECT` + calendarEventColumns + `
		FROM
		    calendar_events
		WHERE household_id = $1
		  AND (
		    (
		      recurrence_rule IS NULL
		      AND starts_at >= $2
		      AND starts_at <= $3
		    )
		    OR (
		      recurrence_rule IS NOT NULL
		      AND starts_at <= $3
		    )
		  )`
	events := make([]CalendarEvent, 0, 1)
	err := store.db.SelectContext(ctx, &events, query, params.HouseholdID, params.From, params.To)
	if err != nil {
		return nil, err
	}
	return events, nil
}
