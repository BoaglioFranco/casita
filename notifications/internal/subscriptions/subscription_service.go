package subscriptions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/BoaglioFranco/casita/notifications/internal/database"
	"github.com/SherClockHolmes/webpush-go"
)

type NotificationService struct {
	subscriptionStore *SubscriptionStore
	vapidPublicKey    string
	vapidPrivateKey   string
	vapidSubscriber   string
}

type deliveryResult struct {
	subscription PushSubscription
	err          error
}

func NewNotificationService(db *database.Database, vapidPublicKey, vapidPrivateKey, vapidSubscriber string) *NotificationService {
	return &NotificationService{
		subscriptionStore: NewSubscriptionStore(db),
		vapidPublicKey:    vapidPublicKey,
		vapidPrivateKey:   vapidPrivateKey,
		vapidSubscriber:   vapidSubscriber,
	}
}

func (service *NotificationService) Notify(ctx context.Context, request NotificationRequest) error {
	subs, err := service.subscriptionStore.GetSubscriptionsByUser(ctx, request.UserID)
	if err != nil {
		return err
	}

	results := make(chan deliveryResult, len(subs))
	for _, sub := range subs {
		go func(s PushSubscription) {
			err := service.sendNotification(ctx, s, request.Notification)
			results <- deliveryResult{subscription: s, err: err}
		}(sub)
	}

	deliveryErrors := make([]error, 0)
	for range subs {
		result := <-results
		if result.err == nil {
			continue
		}
		var pushErr *PushServiceError
		if errors.As(result.err, &pushErr) && (pushErr.StatusCode == http.StatusNotFound || pushErr.StatusCode == http.StatusGone) {
			if err := service.subscriptionStore.DeleteSubscription(ctx, result.subscription.Endpoint); err != nil {
				deliveryErrors = append(deliveryErrors, fmt.Errorf("remove expired push subscription: %w", err))
			}
			continue
		}
		deliveryErrors = append(deliveryErrors, result.err)
	}
	return errors.Join(deliveryErrors...)
}

// SendNotification sends to one device and returns the push provider result.
func (service *NotificationService) SendNotification(ctx context.Context, subscription PushSubscription, notification Notification) error {
	return service.sendNotification(ctx, subscription, notification)
}

func (service *NotificationService) sendNotification(ctx context.Context, subscription PushSubscription, notification Notification) error {
	payload, err := json.Marshal(notification)
	if err != nil {
		return err
	}
	response, err := webpush.SendNotificationWithContext(
		ctx,
		payload,
		subscription.ToWebpushSubscription(),
		&webpush.Options{
			Subscriber:      service.vapidSubscriber,
			VAPIDPublicKey:  service.vapidPublicKey,
			VAPIDPrivateKey: service.vapidPrivateKey,
			TTL:             24 * 60 * 60,
		},
	)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			return fmt.Errorf("send push request: %w", urlErr.Err)
		}
		return fmt.Errorf("send push request: %w", err)
	}
	defer response.Body.Close()

	body, readErr := io.ReadAll(io.LimitReader(response.Body, 4096))
	if readErr != nil {
		return fmt.Errorf("read push service response: %w", readErr)
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return &PushServiceError{
			StatusCode: response.StatusCode,
			Status:     response.Status,
			Detail:     strings.TrimSpace(string(body)),
			RetryAfter: parseRetryAfter(response.Header.Get("Retry-After"), time.Now()),
		}
	}

	return nil
}

// parseRetryAfter returns 0 for a missing, malformed or past value.
func parseRetryAfter(header string, now time.Time) time.Duration {
	header = strings.TrimSpace(header)
	if header == "" {
		return 0
	}
	if seconds, err := strconv.Atoi(header); err == nil {
		return max(time.Duration(seconds)*time.Second, 0)
	}
	if date, err := http.ParseTime(header); err == nil {
		return max(date.Sub(now), 0)
	}
	return 0
}
