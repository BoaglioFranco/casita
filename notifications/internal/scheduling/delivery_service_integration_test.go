package scheduling

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BoaglioFranco/casita/notifications/internal/migrations"
	"github.com/BoaglioFranco/casita/notifications/internal/subscriptions"
	"github.com/SherClockHolmes/webpush-go"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestProcessDeliveryResults(t *testing.T) {
	for _, tc := range []struct {
		name       string
		response   int
		attempt    int
		stale      bool
		wantStatus DeliveryStatus
		wantError  bool
		deleted    bool
		retryDelay time.Duration
	}{
		{name: "success", response: 201, attempt: 1, wantStatus: DeliverySent},
		{name: "rate limited", response: 429, attempt: 1, wantStatus: DeliveryPending, wantError: true, retryDelay: time.Minute},
		{name: "server failure backoff", response: 503, attempt: 2, wantStatus: DeliveryPending, wantError: true, retryDelay: 2 * time.Minute},
		{name: "request timeout", response: 408, attempt: 1, wantStatus: DeliveryPending, wantError: true, retryDelay: time.Minute},
		{name: "permanent failure", response: 400, attempt: 1, wantStatus: DeliveryFailed, wantError: true},
		{name: "attempts exhausted", response: 503, attempt: 5, wantStatus: DeliveryFailed, wantError: true},
		{name: "abandoned final attempt", response: 201, attempt: 6, wantStatus: DeliveryFailed, wantError: true},
		{name: "expired not found", response: 404, attempt: 1, deleted: true},
		{name: "expired gone", response: 410, attempt: 1, deleted: true},
		{name: "stale success", response: 201, attempt: 1, stale: true},
		{name: "stale expiry", response: 410, attempt: 1, stale: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := deliveryTestDB(t)
			var requests atomic.Int32
			provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				w.WriteHeader(tc.response)
			}))
			defer provider.Close()
			service := deliveryTestService(t, db)
			delivery := seedClaimedDelivery(t, db, provider.URL, tc.attempt)
			currentToken := *delivery.ClaimToken
			if tc.stale {
				currentToken = uuid.New()
				if err := db.Exec("UPDATE notification_deliveries SET claim_token = ?", currentToken).Error; err != nil {
					t.Fatal(err)
				}
			}

			before := time.Now()
			err := service.processDelivery(context.Background(), delivery)
			if (err != nil) != tc.wantError {
				t.Fatalf("processDelivery error=%v, wantError=%v", err, tc.wantError)
			}
			wantRequests := int32(1)
			if tc.attempt > maxDeliveryAttempts {
				wantRequests = 0
			}
			if requests.Load() != wantRequests {
				t.Fatalf("push requests=%d, want=%d", requests.Load(), wantRequests)
			}

			ctx := context.Background()
			row, err := gorm.G[Delivery](db).First(ctx)
			if tc.deleted {
				if !errors.Is(err, gorm.ErrRecordNotFound) {
					t.Fatalf("expired delivery should be removed by cascade, got %v", err)
				}
				count, err := gorm.G[subscriptions.PushSubscription](db).Count(ctx, "*")
				if err != nil || count != 0 {
					t.Fatalf("subscription count=%d, error=%v", count, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tc.stale {
				if row.Status != DeliveryProcessing || row.ClaimToken == nil || *row.ClaimToken != currentToken || row.LastError == nil || *row.LastError != "previous failure" {
					t.Fatalf("stale worker changed the current claim: %+v", row)
				}
				return
			}
			if row.Status != tc.wantStatus || row.AttemptCount != tc.attempt || row.ClaimToken != nil || row.ClaimedUntil != nil {
				t.Fatalf("unexpected delivery state: %+v", row)
			}
			if (row.LastError != nil) != tc.wantError {
				t.Fatalf("last_error=%v, want error=%v", row.LastError, tc.wantError)
			}
			if tc.retryDelay > 0 && (row.NextAttemptAt.Before(before.Add(tc.retryDelay-time.Second)) || row.NextAttemptAt.After(time.Now().Add(tc.retryDelay))) {
				t.Fatalf("retry time=%v, expected delay %v", row.NextAttemptAt, tc.retryDelay)
			}
		})
	}
}

func TestExpiredSubscriptionCleanupRollsBackOnFailure(t *testing.T) {
	db := deliveryTestDB(t)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusGone)
	}))
	defer provider.Close()
	delivery := seedClaimedDelivery(t, db, provider.URL, 1)
	if err := db.Exec(`CREATE FUNCTION reject_subscription_delete() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'cleanup blocked'; END; $$;
		CREATE TRIGGER reject_subscription_delete BEFORE DELETE ON push_subscriptions
		FOR EACH ROW EXECUTE FUNCTION reject_subscription_delete();`).Error; err != nil {
		t.Fatal(err)
	}
	err := deliveryTestService(t, db).processDelivery(context.Background(), delivery)
	if err == nil || !strings.Contains(err.Error(), "cleanup blocked") {
		t.Fatalf("expected cleanup error, got %v", err)
	}
	row, err := gorm.G[Delivery](db).First(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if row.Status != DeliveryProcessing || row.ClaimToken == nil || *row.ClaimToken != *delivery.ClaimToken || row.LastError == nil || *row.LastError != "previous failure" {
		t.Fatalf("cleanup failure should roll back the result update: %+v", row)
	}
}

func TestProcessDeliveriesContinuesAfterSendFailure(t *testing.T) {
	db := deliveryTestDB(t)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/failure" {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusCreated)
	}))
	defer provider.Close()
	failing := seedClaimedDelivery(t, db, provider.URL+"/failure", 1)
	successful := seedClaimedDelivery(t, db, provider.URL+"/success", 1)
	if err := db.Exec("UPDATE notification_deliveries SET status = 'pending', attempt_count = 0, claim_token = NULL, claimed_until = NULL").Error; err != nil {
		t.Fatal(err)
	}
	processed, err := deliveryTestService(t, db).processDeliveries(context.Background())
	if err == nil {
		t.Fatal("expected the failed send to be reported")
	}
	if processed != 2 {
		t.Fatalf("processed %d deliveries, want 2", processed)
	}
	for _, want := range []struct {
		id     uuid.UUID
		status DeliveryStatus
	}{{failing.JobID, DeliveryPending}, {successful.JobID, DeliverySent}} {
		row, err := gorm.G[Delivery](db).Where("job_id = ?", want.id).First(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if row.Status != want.status || row.ClaimToken != nil || row.ClaimedUntil != nil {
			t.Fatalf("unexpected independent delivery result: %+v", row)
		}
	}
}

func deliveryTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	admin, err := gorm.Open(postgres.Open(databaseURL), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	adminPool, err := admin.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { adminPool.Close() })
	schema := "delivery_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if err := admin.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := admin.Exec("DROP SCHEMA " + schema + " CASCADE").Error; err != nil {
			t.Error(err)
		}
	})
	u, err := url.Parse(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	query := u.Query()
	query.Set("search_path", schema)
	u.RawQuery = query.Encode()
	if err := migrations.Up(u.String()); err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(postgres.Open(u.String()), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close() })
	return db
}

func deliveryTestService(t *testing.T, db *gorm.DB) *DeliveryService {
	t.Helper()
	privateKey, publicKey, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		t.Fatal(err)
	}
	sender := subscriptions.NewNotificationService(nil, publicKey, privateKey, "push-admin@example.test")
	return NewDeliveryService(db, slog.New(slog.NewJSONHandler(io.Discard, nil)), sender)
}

func seedClaimedDelivery(t *testing.T, db *gorm.DB, endpoint string, attempt int) Delivery {
	t.Helper()
	notification := Notification{ID: uuid.New(), Title: "Reminder", Body: "Time for your event"}
	scheduleID, jobID := uuid.New(), uuid.New()
	subscription := subscriptions.PushSubscription{
		ID: uuid.New(), UserID: uuid.New(), Endpoint: endpoint,
		P256dh: "BNNL5ZaTfK81qhXOx23-wewhigUeFb632jN6LvRWCFH1ubQr77FE_9qV1FuojuRmHP42zmf34rXgW80OvUVDgTk",
		Auth:   "zqbxT6JKstKSY9JKibZLSQ",
	}
	for _, result := range []*gorm.DB{
		db.Exec("INSERT INTO notifications (id, title, body) VALUES (?, ?, ?)", notification.ID, notification.Title, notification.Body),
		db.Exec("INSERT INTO notification_schedules (schedule_id, schedule_version, starts_at, reminder_offset_minutes, notification_id) VALUES (?, 1, now(), 0, ?)", scheduleID, notification.ID),
		db.Exec("INSERT INTO notification_jobs (id, schedule_id, schedule_version, runs_at, status) VALUES (?, ?, 1, now(), 'expanded')", jobID, scheduleID),
		db.Exec("INSERT INTO push_subscriptions (id, user_id, endpoint, p256dh, auth) VALUES (?, ?, ?, ?, ?)", subscription.ID, subscription.UserID, endpoint, subscription.P256dh, subscription.Auth),
	} {
		if result.Error != nil {
			t.Fatal(result.Error)
		}
	}
	delivery := Delivery{
		JobID: jobID, PushSubscriptionID: subscription.ID, Status: DeliveryProcessing,
		AttemptCount: attempt, NextAttemptAt: time.Now().Add(-time.Minute), LastError: new("previous failure"),
		ClaimToken: new(uuid.New()), ClaimedUntil: new(time.Now().Add(30 * time.Second)),
		PushSubscription: subscription,
		Job: Job{ID: jobID, ScheduleID: scheduleID, ScheduleVersion: 1, Schedule: Schedule{
			ScheduleID: scheduleID, ScheduleVersion: 1, NotificationID: notification.ID, Notification: notification,
		}},
	}
	if err := db.Exec(`INSERT INTO notification_deliveries
		(job_id, push_subscription_id, status, attempt_count, next_attempt_at, last_error, claim_token, claimed_until)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, delivery.JobID, delivery.PushSubscriptionID, delivery.Status,
		delivery.AttemptCount, delivery.NextAttemptAt, delivery.LastError, delivery.ClaimToken, delivery.ClaimedUntil).Error; err != nil {
		t.Fatal(err)
	}
	return delivery
}
