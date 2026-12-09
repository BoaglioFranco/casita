package consumer

import (
	"errors"
	"fmt"
	"time"

	"github.com/BoaglioFranco/casita/notifications/internal/scheduling"
	"github.com/google/uuid"
)

// scheduleSnapshot mirrors the API's calendar.ScheduleSnapshot, the value of
// each casita.calendar_event message. Schedule and Notification are nil on
// deleted snapshots.
type scheduleSnapshot struct {
	ScheduleID   uuid.UUID             `json:"schedule_id"`
	Version      int                   `json:"version"`
	Deleted      bool                  `json:"deleted"`
	Schedule     *snapshotSchedule     `json:"schedule"`
	Notification *snapshotNotification `json:"notification"`
	Recipients   []snapshotRecipient   `json:"recipients"`
}

type snapshotSchedule struct {
	StartsAt              time.Time `json:"starts_at"`
	RecurrenceRule        *string   `json:"recurrence_rule"`
	ReminderOffsetMinutes int       `json:"reminder_offset_minutes"`
}

type snapshotNotification struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

type snapshotRecipient struct {
	UserID uuid.UUID `json:"user_id"`
}

// validate rejects snapshots that can never be stored, so they are skipped
// instead of retried.
func (snap *scheduleSnapshot) validate() error {
	if snap.ScheduleID == uuid.Nil {
		return errors.New("missing schedule_id")
	}
	if snap.Version <= 0 {
		return errors.New("version must be positive")
	}
	if snap.Deleted {
		return nil
	}
	if snap.Schedule == nil {
		return errors.New("missing schedule")
	}
	if snap.Schedule.StartsAt.IsZero() {
		return errors.New("missing schedule.starts_at")
	}
	if snap.Schedule.ReminderOffsetMinutes < 0 {
		return errors.New("schedule.reminder_offset_minutes must not be negative")
	}
	if rule := snap.Schedule.RecurrenceRule; rule != nil {
		if _, err := scheduling.ParseRecurrenceRule(*rule, snap.Schedule.StartsAt); err != nil {
			return fmt.Errorf("invalid schedule.recurrence_rule: %w", err)
		}
	}
	if snap.Notification == nil {
		return errors.New("missing notification")
	}
	return nil
}

func (snap *scheduleSnapshot) ToSchedule() scheduling.Schedule {
	schedule := scheduling.Schedule{
		ScheduleID:      snap.ScheduleID,
		ScheduleVersion: snap.Version,
		Deleted:         snap.Deleted,
		Recipients:      make([]scheduling.ScheduleRecipient, len(snap.Recipients)),
	}
	if snap.Schedule != nil {
		schedule.StartsAt = snap.Schedule.StartsAt
		schedule.RecurrenceRule = snap.Schedule.RecurrenceRule
		schedule.ReminderOffsetMinutes = snap.Schedule.ReminderOffsetMinutes
	}
	if snap.Notification != nil {
		schedule.Notification = scheduling.Notification{
			Title: snap.Notification.Title,
			Body:  snap.Notification.Body,
		}
	}
	for i, recipient := range snap.Recipients {
		schedule.Recipients[i] = scheduling.ScheduleRecipient{
			ScheduleID: snap.ScheduleID,
			UserID:     recipient.UserID,
		}
	}
	return schedule
}
