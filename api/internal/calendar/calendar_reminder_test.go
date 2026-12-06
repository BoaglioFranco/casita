package calendar

import "testing"

func TestReminderBody(t *testing.T) {
	for _, tt := range []struct {
		offset int
		want   string
	}{
		{0, "Starting now"},
		{1, "Starts in 1 minute"},
		{10, "Starts in 10 minutes"},
		{60, "Starts in 1 hour"},
		{90, "Starts in 90 minutes"},
		{120, "Starts in 2 hours"},
		{1440, "Starts in 1 day"},
		{1500, "Starts in 25 hours"},
		{2880, "Starts in 2 days"},
	} {
		event := CalendarEvent{NotificationOffsetMinutes: tt.offset}
		if got := event.ReminderBody(); got != tt.want {
			t.Errorf("ReminderBody() with offset %d = %q, want %q", tt.offset, got, tt.want)
		}
	}
}

func TestReminderTitleIsEventName(t *testing.T) {
	event := CalendarEvent{Name: "Dentist"}
	if got := event.ReminderTitle(); got != "Dentist" {
		t.Fatalf("ReminderTitle() = %q, want %q", got, "Dentist")
	}
}
