package calendar

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BoaglioFranco/casita/api/internal/database"
	"github.com/BoaglioFranco/casita/api/migrations"
	"github.com/google/uuid"
)

func integrationDatabase(t *testing.T) *database.Database {
	t.Helper()
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	admin, err := database.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close() })
	schema := "calendar_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.ExecContext(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	u, err := url.Parse(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	if err := migrations.Up(u.String()); err != nil {
		t.Fatal(err)
	}
	db, err := database.New(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

type householdFixture struct {
	householdID uuid.UUID
	memberIDs   []uuid.UUID
}

func createHousehold(t *testing.T, db *database.Database, memberCount int) householdFixture {
	t.Helper()
	ctx := context.Background()
	var fixture householdFixture
	if err := db.GetContext(ctx, &fixture.householdID, `INSERT INTO households (name) VALUES ('Test') RETURNING id`); err != nil {
		t.Fatal(err)
	}
	for range memberCount {
		var userID uuid.UUID
		err := db.GetContext(ctx, &userID, `
			INSERT INTO users (email, password_hash, name, household_id)
			VALUES ($1, 'hash', 'Member', $2) RETURNING id`,
			uuid.NewString()+"@example.test", fixture.householdID)
		if err != nil {
			t.Fatal(err)
		}
		fixture.memberIDs = append(fixture.memberIDs, userID)
	}
	return fixture
}

type outboxRow struct {
	AggregateType string    `db:"aggregate_type"`
	AggregateID   uuid.UUID `db:"aggregate_id"`
	EventType     string    `db:"event_type"`
	Payload       string    `db:"payload"`
}

func outboxRows(t *testing.T, db *database.Database) []outboxRow {
	t.Helper()
	rows := make([]outboxRow, 0)
	err := db.SelectContext(context.Background(), &rows, `
		SELECT aggregate_type, aggregate_id, event_type, payload::text AS payload
		FROM outbox ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestCreateEventWritesOutboxSnapshot(t *testing.T) {
	zero, custom := 0, 30
	for _, tt := range []struct {
		name       string
		offset     *int
		wantOffset int
		wantBody   string
	}{
		{"default offset", nil, 10, "Starts in 10 minutes"},
		{"explicit zero offset", &zero, 0, "Starting now"},
		{"custom offset", &custom, 30, "Starts in 30 minutes"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			db := integrationDatabase(t)
			ctx := context.Background()
			household := createHousehold(t, db, 2)
			createHousehold(t, db, 1)
			service := NewCalendarService(db)

			err := service.CreateEvent(ctx, CreateEventParams{
				HouseholdID:               household.householdID,
				CreatedByUserID:           household.memberIDs[0],
				Name:                      "Dentist",
				StartsAt:                  time.Date(2026, 12, 10, 15, 0, 0, 0, time.UTC),
				NotificationOffsetMinutes: tt.offset,
			})
			if err != nil {
				t.Fatalf("CreateEvent: %v", err)
			}

			var event CalendarEvent
			if err := db.GetContext(ctx, &event, `SELECT`+calendarEventColumns+` FROM calendar_events`); err != nil {
				t.Fatal(err)
			}
			if event.NotificationOffsetMinutes != tt.wantOffset || event.Version != 1 {
				t.Fatalf("stored event offset=%d version=%d, want offset=%d version=1",
					event.NotificationOffsetMinutes, event.Version, tt.wantOffset)
			}

			rows := outboxRows(t, db)
			if len(rows) != 1 {
				t.Fatalf("outbox rows = %d, want 1", len(rows))
			}
			row := rows[0]
			if row.AggregateType != "calendar_event" || row.EventType != "schedule.snapshot" || row.AggregateID != event.ID {
				t.Fatalf("outbox row = %+v, want calendar_event/schedule.snapshot for %s", row, event.ID)
			}

			var snapshot ScheduleSnapshot
			if err := json.Unmarshal([]byte(row.Payload), &snapshot); err != nil {
				t.Fatalf("decode payload %s: %v", row.Payload, err)
			}
			if snapshot.ScheduleID != event.ID || snapshot.Version != 1 || snapshot.Deleted {
				t.Fatalf("snapshot identity = %+v", snapshot)
			}
			if snapshot.Schedule == nil || snapshot.Schedule.ReminderOffsetMinutes != tt.wantOffset ||
				!snapshot.Schedule.StartsAt.Equal(event.StartsAt) {
				t.Fatalf("snapshot schedule = %+v", snapshot.Schedule)
			}
			if snapshot.Notification == nil || snapshot.Notification.Title != "Dentist" ||
				snapshot.Notification.Body != tt.wantBody {
				t.Fatalf("snapshot notification = %+v", snapshot.Notification)
			}
			recipients := make([]uuid.UUID, 0, len(snapshot.Recipients))
			for _, r := range snapshot.Recipients {
				recipients = append(recipients, r.UserID)
			}
			slices.SortFunc(recipients, compareUUIDs)
			want := slices.Clone(household.memberIDs)
			slices.SortFunc(want, compareUUIDs)
			if !slices.Equal(recipients, want) {
				t.Fatalf("recipients = %v, want household members %v", recipients, want)
			}
		})
	}
}

func TestCreateEventRollsBackWhenOutboxInsertFails(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	household := createHousehold(t, db, 1)
	if _, err := db.ExecContext(ctx, `DROP TABLE outbox`); err != nil {
		t.Fatal(err)
	}

	err := NewCalendarService(db).CreateEvent(ctx, CreateEventParams{
		HouseholdID:     household.householdID,
		CreatedByUserID: household.memberIDs[0],
		Name:            "Dentist",
		StartsAt:        time.Now().UTC(),
	})
	if err == nil {
		t.Fatal("CreateEvent succeeded without an outbox table")
	}

	var count int
	if err := db.GetContext(ctx, &count, `SELECT count(*) FROM calendar_events`); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("calendar events after failed outbox insert = %d, want 0", count)
	}
}

func compareUUIDs(a, b uuid.UUID) int {
	return strings.Compare(a.String(), b.String())
}

func createEventForTest(t *testing.T, db *database.Database, household householdFixture) CalendarEvent {
	t.Helper()
	ctx := context.Background()
	err := NewCalendarService(db).CreateEvent(ctx, CreateEventParams{
		HouseholdID:     household.householdID,
		CreatedByUserID: household.memberIDs[0],
		Name:            "Dentist",
		StartsAt:        time.Date(2026, 12, 10, 15, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("CreateEvent: %v", err)
	}
	var event CalendarEvent
	if err := db.GetContext(ctx, &event, `SELECT`+calendarEventColumns+` FROM calendar_events ORDER BY created_at DESC LIMIT 1`); err != nil {
		t.Fatal(err)
	}
	return event
}

func updateParams(event CalendarEvent, householdID uuid.UUID, name string) UpdateEventParams {
	return UpdateEventParams{
		HouseholdID: householdID,
		EventID:     event.ID,
		Name:        name,
		StartsAt:    event.StartsAt.Add(time.Hour),
	}
}

func decodeSnapshot(t *testing.T, row outboxRow) ScheduleSnapshot {
	t.Helper()
	var snapshot ScheduleSnapshot
	if err := json.Unmarshal([]byte(row.Payload), &snapshot); err != nil {
		t.Fatalf("decode payload %s: %v", row.Payload, err)
	}
	return snapshot
}

func TestUpdateEventWritesIncreasingSnapshotVersions(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	household := createHousehold(t, db, 2)
	event := createEventForTest(t, db, household)
	service := NewCalendarService(db)

	for _, name := range []string{"Dentist (moved)", "Dentist (moved again)"} {
		if err := service.UpdateEvent(ctx, updateParams(event, household.householdID, name)); err != nil {
			t.Fatalf("UpdateEvent: %v", err)
		}
	}

	rows := outboxRows(t, db)
	if len(rows) != 3 {
		t.Fatalf("outbox rows = %d, want 3 (create + 2 updates)", len(rows))
	}
	for i, wantName := range []string{"Dentist", "Dentist (moved)", "Dentist (moved again)"} {
		if rows[i].AggregateID != event.ID {
			t.Fatalf("row %d aggregate ID = %s, want %s", i, rows[i].AggregateID, event.ID)
		}
		snapshot := decodeSnapshot(t, rows[i])
		if snapshot.Version != i+1 || snapshot.Deleted {
			t.Fatalf("row %d version=%d deleted=%v, want version %d", i, snapshot.Version, snapshot.Deleted, i+1)
		}
		if snapshot.Notification == nil || snapshot.Notification.Title != wantName {
			t.Fatalf("row %d notification = %+v, want title %q", i, snapshot.Notification, wantName)
		}
		if len(snapshot.Recipients) != len(household.memberIDs) {
			t.Fatalf("row %d recipients = %d, want %d", i, len(snapshot.Recipients), len(household.memberIDs))
		}
	}
	last := decodeSnapshot(t, rows[2])
	if last.Schedule == nil || !last.Schedule.StartsAt.Equal(event.StartsAt.Add(time.Hour)) {
		t.Fatalf("last snapshot schedule = %+v, want moved start", last.Schedule)
	}
}

func TestUpdateEventRejectsMissingOrForeignEvent(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	household := createHousehold(t, db, 1)
	otherHousehold := createHousehold(t, db, 1)
	event := createEventForTest(t, db, household)
	service := NewCalendarService(db)

	missing := updateParams(event, household.householdID, "Renamed")
	missing.EventID = uuid.New()
	if err := service.UpdateEvent(ctx, missing); !errors.Is(err, ErrEventNotFound) {
		t.Fatalf("missing event error = %v, want ErrEventNotFound", err)
	}
	if err := service.UpdateEvent(ctx, updateParams(event, otherHousehold.householdID, "Renamed")); !errors.Is(err, ErrEventNotFound) {
		t.Fatalf("foreign household error = %v, want ErrEventNotFound", err)
	}

	if rows := outboxRows(t, db); len(rows) != 1 {
		t.Fatalf("outbox rows = %d, want only the create snapshot", len(rows))
	}
	var stored CalendarEvent
	if err := db.GetContext(ctx, &stored, `SELECT`+calendarEventColumns+` FROM calendar_events WHERE id = $1`, event.ID); err != nil {
		t.Fatal(err)
	}
	if stored.Name != "Dentist" || stored.Version != 1 {
		t.Fatalf("stored event name=%q version=%d, want unchanged", stored.Name, stored.Version)
	}
}

func TestUpdateEventRollsBackWhenOutboxInsertFails(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	household := createHousehold(t, db, 1)
	event := createEventForTest(t, db, household)
	if _, err := db.ExecContext(ctx, `DROP TABLE outbox`); err != nil {
		t.Fatal(err)
	}

	if err := NewCalendarService(db).UpdateEvent(ctx, updateParams(event, household.householdID, "Renamed")); err == nil {
		t.Fatal("UpdateEvent succeeded without an outbox table")
	}

	var stored CalendarEvent
	if err := db.GetContext(ctx, &stored, `SELECT`+calendarEventColumns+` FROM calendar_events WHERE id = $1`, event.ID); err != nil {
		t.Fatal(err)
	}
	if stored.Name != "Dentist" || stored.Version != 1 {
		t.Fatalf("stored event name=%q version=%d, want unchanged after rollback", stored.Name, stored.Version)
	}
}

func TestDeleteEventWritesDeletedSnapshot(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	household := createHousehold(t, db, 2)
	event := createEventForTest(t, db, household)
	service := NewCalendarService(db)
	if err := service.UpdateEvent(ctx, updateParams(event, household.householdID, "Renamed")); err != nil {
		t.Fatalf("UpdateEvent: %v", err)
	}

	if err := service.DeleteEvent(ctx, DeleteEventParams{HouseholdID: household.householdID, EventID: event.ID}); err != nil {
		t.Fatalf("DeleteEvent: %v", err)
	}

	var count int
	if err := db.GetContext(ctx, &count, `SELECT count(*) FROM calendar_events WHERE id = $1`, event.ID); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("event still exists after delete")
	}

	rows := outboxRows(t, db)
	if len(rows) != 3 {
		t.Fatalf("outbox rows = %d, want 3 (create, update, delete)", len(rows))
	}
	last := rows[2]
	if last.AggregateID != event.ID || last.EventType != "schedule.snapshot" {
		t.Fatalf("delete outbox row = %+v", last)
	}
	snapshot := decodeSnapshot(t, last)
	if !snapshot.Deleted || snapshot.Version != 3 || snapshot.ScheduleID != event.ID {
		t.Fatalf("deleted snapshot = %+v, want deleted version 3", snapshot)
	}
	if snapshot.Schedule != nil || snapshot.Notification != nil || snapshot.Recipients != nil {
		t.Fatalf("deleted snapshot carries content: %s", last.Payload)
	}
}

func TestDeleteEventRejectsMissingOrForeignEvent(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	household := createHousehold(t, db, 1)
	otherHousehold := createHousehold(t, db, 1)
	event := createEventForTest(t, db, household)
	service := NewCalendarService(db)

	if err := service.DeleteEvent(ctx, DeleteEventParams{HouseholdID: household.householdID, EventID: uuid.New()}); !errors.Is(err, ErrEventNotFound) {
		t.Fatalf("missing event error = %v, want ErrEventNotFound", err)
	}
	if err := service.DeleteEvent(ctx, DeleteEventParams{HouseholdID: otherHousehold.householdID, EventID: event.ID}); !errors.Is(err, ErrEventNotFound) {
		t.Fatalf("foreign household error = %v, want ErrEventNotFound", err)
	}

	var count int
	if err := db.GetContext(ctx, &count, `SELECT count(*) FROM calendar_events WHERE id = $1`, event.ID); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("event was deleted by a foreign household")
	}
	if rows := outboxRows(t, db); len(rows) != 1 {
		t.Fatalf("outbox rows = %d, want only the create snapshot", len(rows))
	}
}

func TestDeleteEventRollsBackWhenOutboxInsertFails(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	household := createHousehold(t, db, 1)
	event := createEventForTest(t, db, household)
	if _, err := db.ExecContext(ctx, `DROP TABLE outbox`); err != nil {
		t.Fatal(err)
	}

	err := NewCalendarService(db).DeleteEvent(ctx, DeleteEventParams{HouseholdID: household.householdID, EventID: event.ID})
	if err == nil {
		t.Fatal("DeleteEvent succeeded without an outbox table")
	}

	var count int
	if err := db.GetContext(ctx, &count, `SELECT count(*) FROM calendar_events WHERE id = $1`, event.ID); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("event was deleted despite the failed outbox insert")
	}
}
