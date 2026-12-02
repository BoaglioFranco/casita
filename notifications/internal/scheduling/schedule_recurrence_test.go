package scheduling

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestScheduleExpand(t *testing.T) {
	start := time.Date(2026, time.November, 28, 22, 0, 0, 0, time.UTC)
	reminder := start.Add(-10 * time.Minute)
	daily := "FREQ=DAILY;COUNT=3"
	fortnightly := "FREQ=WEEKLY;INTERVAL=2;COUNT=2"
	invalid := "not an rrule"

	for _, tc := range []struct {
		name      string
		rule      *string
		lower     time.Time
		upper     time.Time
		want      []time.Time
		wantError bool
	}{
		{name: "one-time lower boundary included", lower: reminder, upper: start, want: []time.Time{reminder}},
		{name: "one-time upper boundary excluded", lower: reminder.Add(-time.Hour), upper: reminder},
		{name: "one-time outside window", lower: start, upper: start.Add(time.Hour)},
		{name: "empty window", lower: reminder, upper: reminder},
		{name: "reversed window", lower: start, upper: reminder, wantError: true},
		{name: "daily half-open boundaries", rule: &daily, lower: reminder, upper: reminder.Add(48 * time.Hour), want: []time.Time{reminder, reminder.Add(24 * time.Hour)}},
		{name: "event outside reminder window", rule: &daily, lower: reminder.Add(-time.Minute), upper: reminder.Add(time.Minute), want: []time.Time{reminder}},
		{name: "count exhausted", rule: &daily, lower: reminder.Add(72 * time.Hour), upper: reminder.Add(96 * time.Hour)},
		{name: "every two weeks", rule: &fortnightly, lower: reminder, upper: reminder.Add(15 * 24 * time.Hour), want: []time.Time{reminder, reminder.Add(14 * 24 * time.Hour)}},
		{name: "invalid recurrence", rule: &invalid, lower: reminder, upper: start, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			schedule := Schedule{
				ScheduleID: uuid.New(), ScheduleVersion: 3, NotificationID: uuid.New(),
				StartsAt:       start.In(time.FixedZone("UTC-3", -3*60*60)),
				RecurrenceRule: tc.rule, ReminderOffsetMinutes: 10,
			}
			got, err := schedule.Expand(tc.lower, tc.upper)
			if (err != nil) != tc.wantError {
				t.Fatalf("error=%v, wantError=%v", err, tc.wantError)
			}
			if tc.wantError {
				return
			}
			if len(got) != len(tc.want) {
				t.Fatalf("got %d jobs, want %d: %v", len(got), len(tc.want), got)
			}
			for i, job := range got {
				if !job.RunsAt.Equal(tc.want[i]) || job.RunsAt.Location() != time.UTC {
					t.Errorf("time=%v, want=%v in UTC", job.RunsAt, tc.want[i])
				}
				if job.ScheduleID != schedule.ScheduleID || job.ScheduleVersion != schedule.ScheduleVersion {
					t.Error("schedule metadata not preserved")
				}
				if job.ID != uuid.Nil || job.Status != JobPending {
					t.Error("expected a pending job without a generated ID")
				}
			}
		})
	}
}
