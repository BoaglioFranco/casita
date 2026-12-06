package calendar

import (
	"time"

	"github.com/BoaglioFranco/casita/api/internal/outbox"
	"github.com/google/uuid"
)

const (
	scheduleAggregateType     outbox.AggregateType = "calendar_event"
	scheduleSnapshotEventType outbox.EventType     = "schedule.snapshot"
)

// ScheduleSnapshot is the full current state of the notification schedule
// derived from one calendar event; ScheduleID is the event's ID. Deleted
// snapshots omit Schedule, Notification and Recipients.
type ScheduleSnapshot struct {
	ScheduleID   uuid.UUID             `json:"schedule_id"`
	Version      int                   `json:"version"`
	Deleted      bool                  `json:"deleted"`
	Schedule     *SnapshotSchedule     `json:"schedule,omitempty"`
	Notification *SnapshotNotification `json:"notification,omitempty"`
	Recipients   []SnapshotRecipient   `json:"recipients,omitempty"`
}

type SnapshotSchedule struct {
	StartsAt              time.Time `json:"starts_at"`
	RecurrenceRule        *string   `json:"recurrence_rule"`
	ReminderOffsetMinutes int       `json:"reminder_offset_minutes"`
}

type SnapshotNotification struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

type SnapshotRecipient struct {
	UserID uuid.UUID `json:"user_id"`
}

func eventToSnapshot(event CalendarEvent, recipients []uuid.UUID) ScheduleSnapshot {
	snapshotRecipients := make([]SnapshotRecipient, len(recipients))
	for i := range recipients {
		snapshotRecipients[i] = SnapshotRecipient{UserID: recipients[i]}
	}
	return ScheduleSnapshot{
		ScheduleID: event.ID,
		Version:    event.Version,
		Deleted:    false,
		Recipients: snapshotRecipients,
		Notification: &SnapshotNotification{
			Title: event.ReminderTitle(),
			Body:  event.ReminderBody(),
		},
		Schedule: &SnapshotSchedule{
			StartsAt:              event.StartsAt,
			RecurrenceRule:        event.RecurrenceRule,
			ReminderOffsetMinutes: event.NotificationOffsetMinutes,
		},
	}
}

func deletedSnapshot(eventID uuid.UUID, lastVersion int) ScheduleSnapshot {
	return ScheduleSnapshot{
		ScheduleID: eventID,
		Version:    lastVersion + 1,
		Deleted:    true,
	}
}

func (snapshot *ScheduleSnapshot) toOutboxMessage() outbox.InsertMessageParams {
	return outbox.InsertMessageParams{
		AggregateType: scheduleAggregateType,
		AggregateID:   snapshot.ScheduleID,
		EventType:     scheduleSnapshotEventType,
		Payload:       snapshot,
	}
}
