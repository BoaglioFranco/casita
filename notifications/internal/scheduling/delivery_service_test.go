package scheduling

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/BoaglioFranco/casita/notifications/internal/subscriptions"
)

func TestDecideDeliveryOutcome(t *testing.T) {
	pushErr := func(code int) error {
		return fmt.Errorf("send: %w", &subscriptions.PushServiceError{StatusCode: code, Status: http.StatusText(code)})
	}
	rateLimited := func(retryAfter time.Duration) error {
		return &subscriptions.PushServiceError{StatusCode: http.StatusTooManyRequests, RetryAfter: retryAfter}
	}

	for _, tc := range []struct {
		name     string
		sendErr  error
		attempts int
		want     deliveryOutcome
	}{
		{name: "success", attempts: 1, want: deliveryOutcome{status: DeliverySent}},
		{name: "404 deletes subscription", sendErr: pushErr(http.StatusNotFound), attempts: 1, want: deliveryOutcome{status: DeliveryFailed, expiredSubscription: true}},
		{name: "410 deletes subscription", sendErr: pushErr(http.StatusGone), attempts: 1, want: deliveryOutcome{status: DeliveryFailed, expiredSubscription: true}},
		{name: "410 on last attempt still deletes", sendErr: pushErr(http.StatusGone), attempts: maxDeliveryAttempts, want: deliveryOutcome{status: DeliveryFailed, expiredSubscription: true}},
		{name: "400 is permanent", sendErr: pushErr(http.StatusBadRequest), attempts: 1, want: deliveryOutcome{status: DeliveryFailed}},
		{name: "413 is permanent", sendErr: pushErr(http.StatusRequestEntityTooLarge), attempts: 1, want: deliveryOutcome{status: DeliveryFailed}},
		{name: "unknown error is permanent", sendErr: errors.New("boom"), attempts: 1, want: deliveryOutcome{status: DeliveryFailed}},
		{name: "408 retries", sendErr: pushErr(http.StatusRequestTimeout), attempts: 1, want: deliveryOutcome{status: DeliveryPending, retryDelay: time.Minute}},
		{name: "429 retries", sendErr: pushErr(http.StatusTooManyRequests), attempts: 1, want: deliveryOutcome{status: DeliveryPending, retryDelay: time.Minute}},
		{name: "503 retries", sendErr: pushErr(http.StatusServiceUnavailable), attempts: 1, want: deliveryOutcome{status: DeliveryPending, retryDelay: time.Minute}},
		{name: "timeout retries", sendErr: context.DeadlineExceeded, attempts: 1, want: deliveryOutcome{status: DeliveryPending, retryDelay: time.Minute}},
		{name: "unexpected EOF retries", sendErr: io.ErrUnexpectedEOF, attempts: 1, want: deliveryOutcome{status: DeliveryPending, retryDelay: time.Minute}},
		{name: "backoff after attempt 2", sendErr: pushErr(http.StatusBadGateway), attempts: 2, want: deliveryOutcome{status: DeliveryPending, retryDelay: 2 * time.Minute}},
		{name: "backoff after attempt 3", sendErr: pushErr(http.StatusBadGateway), attempts: 3, want: deliveryOutcome{status: DeliveryPending, retryDelay: 4 * time.Minute}},
		{name: "backoff after attempt 4", sendErr: pushErr(http.StatusBadGateway), attempts: 4, want: deliveryOutcome{status: DeliveryPending, retryDelay: 8 * time.Minute}},
		{name: "retry-after longer than backoff wins", sendErr: rateLimited(10 * time.Minute), attempts: 1, want: deliveryOutcome{status: DeliveryPending, retryDelay: 10 * time.Minute}},
		{name: "backoff longer than retry-after wins", sendErr: rateLimited(30 * time.Second), attempts: 3, want: deliveryOutcome{status: DeliveryPending, retryDelay: 4 * time.Minute}},
		{name: "retry-after capped", sendErr: rateLimited(24 * time.Hour), attempts: 1, want: deliveryOutcome{status: DeliveryPending, retryDelay: maxRetryAfter}},
		{name: "retry-after ignored when attempts exhausted", sendErr: rateLimited(10 * time.Minute), attempts: maxDeliveryAttempts, want: deliveryOutcome{status: DeliveryFailed}},
		{name: "attempts exhausted", sendErr: pushErr(http.StatusBadGateway), attempts: maxDeliveryAttempts, want: deliveryOutcome{status: DeliveryFailed}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := decideDeliveryOutcome(tc.sendErr, tc.attempts)
			if got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestDeliveryBackoffClampsInvalidAttemptCount(t *testing.T) {
	for _, attempts := range []int{0, -1} {
		if got := deliveryBackoff(attempts); got != deliveryRetryDelay {
			t.Fatalf("deliveryBackoff(%d) = %v, want %v", attempts, got, deliveryRetryDelay)
		}
	}
}
