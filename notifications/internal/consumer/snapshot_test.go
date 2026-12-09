package consumer

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestDecodeCapturedSnapshot(t *testing.T) {
	// Captured from casita.calendar_event; see plans/outbox-reader-debezium-kafka.md.
	value := `{"deleted":false,"version":2,"schedule":{"starts_at":"2026-12-10T19:00:00Z","recurrence_rule":"FREQ=WEEKLY","reminder_offset_minutes":60},"recipients":[{"user_id":"0193a000-0000-7000-8000-0000000000a1"}],"schedule_id":"0193a000-0000-7000-8000-00000000c0de","notification":{"body":"Starts in 1 hour","title":"Dentist"}}`

	var snapshot scheduleSnapshot
	if err := json.Unmarshal([]byte(value), &snapshot); err != nil {
		t.Fatal(err)
	}
	if err := snapshot.validate(); err != nil {
		t.Fatal(err)
	}

	schedule := snapshot.ToSchedule()
	scheduleID := uuid.MustParse("0193a000-0000-7000-8000-00000000c0de")
	if schedule.ScheduleID != scheduleID || schedule.ScheduleVersion != 2 || schedule.Deleted {
		t.Fatalf("schedule identity = %s v%d deleted=%v", schedule.ScheduleID, schedule.ScheduleVersion, schedule.Deleted)
	}
	if !schedule.StartsAt.Equal(time.Date(2026, 12, 10, 19, 0, 0, 0, time.UTC)) ||
		schedule.ReminderOffsetMinutes != 60 ||
		schedule.RecurrenceRule == nil || *schedule.RecurrenceRule != "FREQ=WEEKLY" {
		t.Fatalf("schedule timing = %v, %d, %v", schedule.StartsAt, schedule.ReminderOffsetMinutes, schedule.RecurrenceRule)
	}
	if schedule.Notification.Title != "Dentist" || schedule.Notification.Body != "Starts in 1 hour" {
		t.Fatalf("notification = %+v", schedule.Notification)
	}
	if len(schedule.Recipients) != 1 ||
		schedule.Recipients[0].ScheduleID != scheduleID ||
		schedule.Recipients[0].UserID != uuid.MustParse("0193a000-0000-7000-8000-0000000000a1") {
		t.Fatalf("recipients = %+v", schedule.Recipients)
	}
}

func TestValidateSnapshot(t *testing.T) {
	valid := func() scheduleSnapshot {
		return scheduleSnapshot{
			ScheduleID:   uuid.New(),
			Version:      1,
			Schedule:     &snapshotSchedule{StartsAt: time.Now(), ReminderOffsetMinutes: 30},
			Notification: &snapshotNotification{Title: "Dentist", Body: "Starts in 30 minutes"},
		}
	}

	tests := []struct {
		name    string
		modify  func(*scheduleSnapshot)
		wantErr bool
	}{
		{"valid", func(*scheduleSnapshot) {}, false},
		{"valid recurrence", func(s *scheduleSnapshot) { s.Schedule.RecurrenceRule = new("FREQ=WEEKLY;BYDAY=MO") }, false},
		{"no recipients", func(s *scheduleSnapshot) { s.Recipients = nil }, false},
		{"deleted without schedule or notification", func(s *scheduleSnapshot) {
			s.Deleted, s.Schedule, s.Notification = true, nil, nil
		}, false},
		{"missing schedule_id", func(s *scheduleSnapshot) { s.ScheduleID = uuid.Nil }, true},
		{"zero version", func(s *scheduleSnapshot) { s.Version = 0 }, true},
		{"deleted with zero version", func(s *scheduleSnapshot) { s.Deleted, s.Version = true, 0 }, true},
		{"missing schedule", func(s *scheduleSnapshot) { s.Schedule = nil }, true},
		{"missing starts_at", func(s *scheduleSnapshot) { s.Schedule.StartsAt = time.Time{} }, true},
		{"negative reminder offset", func(s *scheduleSnapshot) { s.Schedule.ReminderOffsetMinutes = -1 }, true},
		{"invalid recurrence", func(s *scheduleSnapshot) { s.Schedule.RecurrenceRule = new("FREQ=SOMETIMES") }, true},
		{"missing notification", func(s *scheduleSnapshot) { s.Notification = nil }, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			snapshot := valid()
			tt.modify(&snapshot)
			err := snapshot.validate()
			if (err != nil) != tt.wantErr {
				t.Fatalf("validate() = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}
