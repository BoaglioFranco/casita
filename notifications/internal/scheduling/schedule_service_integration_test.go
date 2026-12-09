package scheduling

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestProcessScheduleCreatesSchedule(t *testing.T) {
	db := deliveryTestDB(t)
	service := scheduleTestService(db)
	userA, userB := uuid.New(), uuid.New()
	schedule := testSchedule(uuid.New(), 1, "Dentist", userA, userB)

	if err := service.ProcessSchedule(context.Background(), schedule); err != nil {
		t.Fatal(err)
	}

	stored := storedSchedule(t, db, schedule.ScheduleID)
	if stored.ScheduleVersion != 1 || stored.Deleted {
		t.Fatalf("schedule = v%d deleted=%v", stored.ScheduleVersion, stored.Deleted)
	}
	if !stored.StartsAt.Equal(schedule.StartsAt) || stored.ReminderOffsetMinutes != 30 {
		t.Fatalf("schedule timing = %v, %d", stored.StartsAt, stored.ReminderOffsetMinutes)
	}
	if stored.Notification.ID == uuid.Nil || stored.Notification.Title != "Dentist" {
		t.Fatalf("notification = %+v", stored.Notification)
	}
	assertRecipients(t, stored, userA, userB)
	assertJobs(t, db, schedule.ScheduleID, map[int]int{1: 1})
}

func TestProcessScheduleAppliesNewerVersion(t *testing.T) {
	db := deliveryTestDB(t)
	service := scheduleTestService(db)
	ctx := context.Background()
	scheduleID, userA, userB := uuid.New(), uuid.New(), uuid.New()

	if err := service.ProcessSchedule(ctx, testSchedule(scheduleID, 1, "Dentist", userA)); err != nil {
		t.Fatal(err)
	}
	original := storedSchedule(t, db, scheduleID)

	updated := testSchedule(scheduleID, 2, "Dentist (moved)", userB)
	updated.StartsAt = updated.StartsAt.Add(time.Hour)
	if err := service.ProcessSchedule(ctx, updated); err != nil {
		t.Fatal(err)
	}

	stored := storedSchedule(t, db, scheduleID)
	if stored.ScheduleVersion != 2 || !stored.StartsAt.Equal(updated.StartsAt) {
		t.Fatalf("schedule = v%d starts %v", stored.ScheduleVersion, stored.StartsAt)
	}
	if stored.NotificationID != original.NotificationID {
		t.Fatalf("notification replaced: %s -> %s", original.NotificationID, stored.NotificationID)
	}
	if stored.Notification.Title != "Dentist (moved)" {
		t.Fatalf("notification title = %q", stored.Notification.Title)
	}
	assertNotificationCount(t, db, 1)
	assertRecipients(t, stored, userB)
	assertJobs(t, db, scheduleID, map[int]int{1: 1, 2: 1})
}

func TestProcessScheduleIgnoresStaleAndDuplicateVersions(t *testing.T) {
	db := deliveryTestDB(t)
	service := scheduleTestService(db)
	ctx := context.Background()
	scheduleID, userA, userB := uuid.New(), uuid.New(), uuid.New()

	if err := service.ProcessSchedule(ctx, testSchedule(scheduleID, 2, "Current", userA)); err != nil {
		t.Fatal(err)
	}
	for _, version := range []int{2, 1} {
		if err := service.ProcessSchedule(ctx, testSchedule(scheduleID, version, "Stale", userB)); err != nil {
			t.Fatalf("version %d: %v", version, err)
		}
	}

	stored := storedSchedule(t, db, scheduleID)
	if stored.ScheduleVersion != 2 || stored.Notification.Title != "Current" {
		t.Fatalf("schedule = v%d %q", stored.ScheduleVersion, stored.Notification.Title)
	}
	assertNotificationCount(t, db, 1)
	assertRecipients(t, stored, userA)
	assertJobs(t, db, scheduleID, map[int]int{2: 1})
}

func TestProcessScheduleDeletesSchedule(t *testing.T) {
	db := deliveryTestDB(t)
	service := scheduleTestService(db)
	ctx := context.Background()
	scheduleID, user := uuid.New(), uuid.New()

	if err := service.ProcessSchedule(ctx, testSchedule(scheduleID, 1, "Dentist", user)); err != nil {
		t.Fatal(err)
	}
	if err := service.ProcessSchedule(ctx, deletedSchedule(scheduleID, 2)); err != nil {
		t.Fatal(err)
	}

	stored := storedSchedule(t, db, scheduleID)
	if !stored.Deleted || stored.ScheduleVersion != 2 {
		t.Fatalf("schedule = v%d deleted=%v", stored.ScheduleVersion, stored.Deleted)
	}
	if stored.Notification.Title != "Dentist" {
		t.Fatalf("notification title = %q", stored.Notification.Title)
	}
	assertJobs(t, db, scheduleID, map[int]int{1: 1})

	// A late update must not bring the deleted schedule back.
	if err := service.ProcessSchedule(ctx, testSchedule(scheduleID, 1, "Resurrected", user)); err != nil {
		t.Fatal(err)
	}
	stored = storedSchedule(t, db, scheduleID)
	if !stored.Deleted || stored.ScheduleVersion != 2 {
		t.Fatalf("after stale update: schedule = v%d deleted=%v", stored.ScheduleVersion, stored.Deleted)
	}
}

func TestProcessScheduleSkipsDeleteOfUnknownSchedule(t *testing.T) {
	db := deliveryTestDB(t)
	service := scheduleTestService(db)
	scheduleID := uuid.New()

	if err := service.ProcessSchedule(context.Background(), deletedSchedule(scheduleID, 3)); err != nil {
		t.Fatal(err)
	}

	_, err := gorm.G[Schedule](db).Where("schedule_id = ?", scheduleID).First(context.Background())
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("schedule lookup error = %v, want not found", err)
	}
	assertNotificationCount(t, db, 0)
}

func TestProcessScheduleExpandsRecurringSchedule(t *testing.T) {
	db := deliveryTestDB(t)
	service := scheduleTestService(db)
	schedule := testSchedule(uuid.New(), 1, "Standup", uuid.New())
	schedule.StartsAt = time.Now().Add(-48 * time.Hour).UTC().Truncate(time.Second)
	schedule.RecurrenceRule = new("FREQ=DAILY")

	if err := service.ProcessSchedule(context.Background(), schedule); err != nil {
		t.Fatal(err)
	}

	// Daily occurrences inside the 7-day horizon, none in the past.
	assertJobs(t, db, schedule.ScheduleID, map[int]int{1: 7})
}

func scheduleTestService(db *gorm.DB) *ScheduleService {
	return NewScheduleService(db, slog.New(slog.NewJSONHandler(io.Discard, nil)))
}

// testSchedule builds the Schedule the consumer maps from a non-deleted
// snapshot; its reminder falls inside the job generation horizon.
func testSchedule(scheduleID uuid.UUID, version int, title string, userIDs ...uuid.UUID) Schedule {
	recipients := make([]ScheduleRecipient, len(userIDs))
	for i, userID := range userIDs {
		recipients[i] = ScheduleRecipient{ScheduleID: scheduleID, UserID: userID}
	}
	return Schedule{
		ScheduleID:            scheduleID,
		ScheduleVersion:       version,
		StartsAt:              time.Now().Add(24 * time.Hour).UTC().Truncate(time.Second),
		ReminderOffsetMinutes: 30,
		Notification:          Notification{Title: title, Body: "Starts in 30 minutes"},
		Recipients:            recipients,
	}
}

func deletedSchedule(scheduleID uuid.UUID, version int) Schedule {
	return Schedule{ScheduleID: scheduleID, ScheduleVersion: version, Deleted: true}
}

func storedSchedule(t *testing.T, db *gorm.DB, scheduleID uuid.UUID) Schedule {
	t.Helper()
	schedule, err := gorm.G[Schedule](db).
		Preload("Notification", nil).
		Preload("Recipients", nil).
		Where("schedule_id = ?", scheduleID).
		First(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return schedule
}

func assertRecipients(t *testing.T, schedule Schedule, want ...uuid.UUID) {
	t.Helper()
	got := make([]uuid.UUID, len(schedule.Recipients))
	for i, recipient := range schedule.Recipients {
		got[i] = recipient.UserID
	}
	sortUUIDs := func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) }
	slices.SortFunc(got, sortUUIDs)
	want = slices.Clone(want)
	slices.SortFunc(want, sortUUIDs)
	if !slices.Equal(got, want) {
		t.Fatalf("recipients = %v, want %v", got, want)
	}
}

func assertNotificationCount(t *testing.T, db *gorm.DB, want int64) {
	t.Helper()
	got, err := gorm.G[Notification](db).Count(context.Background(), "*")
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("notifications = %d, want %d", got, want)
	}
}

// assertJobs checks the number of pending jobs per schedule version.
func assertJobs(t *testing.T, db *gorm.DB, scheduleID uuid.UUID, want map[int]int) {
	t.Helper()
	jobs, err := gorm.G[Job](db).Where("schedule_id = ?", scheduleID).Find(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := map[int]int{}
	for _, job := range jobs {
		if job.Status != JobPending {
			t.Fatalf("job %s status = %s", job.ID, job.Status)
		}
		got[job.ScheduleVersion]++
	}
	if len(got) != len(want) {
		t.Fatalf("jobs per version = %v, want %v", got, want)
	}
	for version, count := range want {
		if got[version] != count {
			t.Fatalf("jobs per version = %v, want %v", got, want)
		}
	}
}
