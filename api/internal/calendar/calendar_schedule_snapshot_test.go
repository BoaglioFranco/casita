package calendar

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestEventToSnapshot(t *testing.T) {
	rule := "FREQ=WEEKLY"
	event := CalendarEvent{
		ID:                        uuid.New(),
		Name:                      "Dentist",
		StartsAt:                  time.Date(2026, 12, 10, 15, 0, 0, 0, time.UTC),
		NotificationOffsetMinutes: 10,
		RecurrenceRule:            &rule,
		Version:                   3,
	}
	recipients := []uuid.UUID{uuid.New(), uuid.New()}

	snapshot := eventToSnapshot(event, recipients)

	if snapshot.ScheduleID != event.ID || snapshot.Version != 3 || snapshot.Deleted {
		t.Fatalf("identity fields = %+v", snapshot)
	}
	if snapshot.Schedule == nil || !snapshot.Schedule.StartsAt.Equal(event.StartsAt) ||
		snapshot.Schedule.RecurrenceRule == nil || *snapshot.Schedule.RecurrenceRule != rule ||
		snapshot.Schedule.ReminderOffsetMinutes != 10 {
		t.Fatalf("schedule = %+v", snapshot.Schedule)
	}
	if snapshot.Notification == nil || snapshot.Notification.Title != "Dentist" ||
		snapshot.Notification.Body != "Starts in 10 minutes" {
		t.Fatalf("notification = %+v", snapshot.Notification)
	}
	gotRecipients := make([]uuid.UUID, 0, len(snapshot.Recipients))
	for _, r := range snapshot.Recipients {
		gotRecipients = append(gotRecipients, r.UserID)
	}
	if !slices.Equal(gotRecipients, recipients) {
		t.Fatalf("recipients = %v, want %v", gotRecipients, recipients)
	}
}

func TestEventToSnapshotOneTimeEventSendsNullRule(t *testing.T) {
	event := CalendarEvent{ID: uuid.New(), Version: 1, StartsAt: time.Now().UTC()}

	raw, err := json.Marshal(eventToSnapshot(event, []uuid.UUID{uuid.New()}))
	if err != nil {
		t.Fatal(err)
	}
	schedule := decodeObject(t, raw)["schedule"].(map[string]any)
	rule, present := schedule["recurrence_rule"]
	if !present || rule != nil {
		t.Fatalf("recurrence_rule present=%v value=%v, want explicit null", present, rule)
	}
}

func TestDeletedSnapshot(t *testing.T) {
	eventID := uuid.New()

	snapshot := deletedSnapshot(eventID, 4)

	if snapshot.ScheduleID != eventID || snapshot.Version != 5 || !snapshot.Deleted {
		t.Fatalf("identity fields = %+v", snapshot)
	}

	raw, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	fields := decodeObject(t, raw)
	for _, key := range []string{"schedule", "notification", "recipients"} {
		if _, present := fields[key]; present {
			t.Errorf("deleted snapshot JSON contains %q: %s", key, raw)
		}
	}
	for _, key := range []string{"schedule_id", "version", "deleted"} {
		if _, present := fields[key]; !present {
			t.Errorf("deleted snapshot JSON is missing %q: %s", key, raw)
		}
	}
}

func decodeObject(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatalf("decode %s: %v", raw, err)
	}
	return fields
}

func TestSnapshotToOutboxMessage(t *testing.T) {
	snapshot := deletedSnapshot(uuid.New(), 1)

	message := snapshot.toOutboxMessage()

	if message.AggregateType != "calendar_event" || message.EventType != "schedule.snapshot" {
		t.Fatalf("types = %q/%q", message.AggregateType, message.EventType)
	}
	if message.AggregateID != snapshot.ScheduleID {
		t.Fatalf("aggregate ID = %s, want schedule ID %s", message.AggregateID, snapshot.ScheduleID)
	}
	if payload, ok := message.Payload.(*ScheduleSnapshot); !ok || payload != &snapshot {
		t.Fatalf("payload = %#v, want the snapshot", message.Payload)
	}
}
