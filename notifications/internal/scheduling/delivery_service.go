package scheduling

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/BoaglioFranco/casita/notifications/internal/subscriptions"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	maxDeliveryAttempts  = 5
	deliveryRetryDelay   = time.Minute
	deliverySendTimeout  = 20 * time.Second
	maxRetryAfter        = time.Hour
	deliveryBatchSize    = 5
	deliveryPollInterval = 30 * time.Second
	deliveryClaimLease   = 30 * time.Second
	// Sending stops this long before the claim expires, so another worker
	// cannot reclaim a delivery that is still being sent.
	deliveryClaimMargin = 5 * time.Second
)

type DeliveryService struct {
	store  *Store
	logger *slog.Logger
	sender *subscriptions.NotificationService
}

func NewDeliveryService(
	db *gorm.DB,
	logger *slog.Logger,
	sender *subscriptions.NotificationService,
) *DeliveryService {
	return &DeliveryService{
		store:  NewStore(db),
		logger: logger.With("component", "deliveries"),
		sender: sender,
	}
}

func (service *DeliveryService) Run(ctx context.Context) {
	service.logger.InfoContext(ctx, "delivery worker started")
	defer service.logger.InfoContext(ctx, "delivery worker stopped")

	for {
		if ctx.Err() != nil {
			return
		}
		deliveriesProcessed, err := service.processDeliveries(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			service.logger.ErrorContext(ctx, "delivery processing failed", "error", err)
		}

		// Have a worker claim deliveries until it processes less than the max
		if deliveriesProcessed == deliveryBatchSize {
			continue
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(deliveryPollInterval):
		}
	}
}

func (service *DeliveryService) claimDeliveries(ctx context.Context) ([]Delivery, error) {
	claimedDeliveries := make([]Delivery, 0)
	err := service.store.WithTx(ctx, func(txStore *Store) error {
		deliveries, err := txStore.GetDeliveries(ctx, deliveryBatchSize)
		if err != nil {
			return err
		}
		if len(deliveries) == 0 {
			return nil
		}

		for i := range deliveries {
			del := &deliveries[i]
			del.AttemptCount += 1
			del.Status = DeliveryProcessing
			del.ClaimToken = new(uuid.New())
			del.ClaimedUntil = new(time.Now().Add(deliveryClaimLease))

			err = txStore.UpdateDelivery(ctx, *del)
			if err != nil {
				return err
			}
		}

		claimedDeliveries = deliveries
		return nil
	})
	if err != nil {
		return nil, err
	}
	return claimedDeliveries, nil
}

func (service *DeliveryService) processDeliveries(ctx context.Context) (int, error) {
	deliveries, err := service.claimDeliveries(ctx)
	if err != nil {
		return 0, err
	}
	if len(deliveries) == 0 {
		return 0, nil
	}
	var wg sync.WaitGroup
	deliveryErrors := make([]error, len(deliveries))

	for i := range deliveries {
		wg.Go(func() {
			deliveryErrors[i] = service.processDelivery(ctx, deliveries[i])
		})
	}

	wg.Wait()
	return len(deliveries), errors.Join(deliveryErrors...)
}

func (service *DeliveryService) processDelivery(ctx context.Context, delivery Delivery) error {
	claimToken := *delivery.ClaimToken
	var sendErr error
	if delivery.AttemptCount > maxDeliveryAttempts {
		sendErr = fmt.Errorf("delivery exceeded %d attempts", maxDeliveryAttempts)
	} else {
		deadline := time.Now().Add(deliverySendTimeout)
		claimDeadline := delivery.ClaimedUntil.Add(-deliveryClaimMargin)
		if claimDeadline.Before(deadline) {
			deadline = claimDeadline
		}
		sendCtx, cancel := context.WithDeadline(ctx, deadline)
		sendErr = service.notify(sendCtx, delivery)
		cancel()
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}

	outcome := decideDeliveryOutcome(sendErr, delivery.AttemptCount)
	delivery.Status = outcome.status
	delivery.LastError = nil
	if sendErr != nil {
		delivery.LastError = new(sendErr.Error())
	}
	if outcome.status == DeliveryPending {
		delivery.NextAttemptAt = time.Now().Add(outcome.retryDelay)
	}
	delivery.ClaimToken = nil
	delivery.ClaimedUntil = nil

	updateErr := service.store.WithTx(ctx, func(txStore *Store) error {
		updated, err := txStore.UpdateDeliveryResult(ctx, delivery, claimToken)
		if err != nil || !updated {
			return err
		}
		if outcome.expiredSubscription {
			return txStore.DeletePushSubscription(ctx, delivery.PushSubscriptionID)
		}
		return nil
	})
	if outcome.expiredSubscription {
		return updateErr
	}
	return errors.Join(sendErr, updateErr)
}

type deliveryOutcome struct {
	status              DeliveryStatus
	retryDelay          time.Duration
	expiredSubscription bool
}

// attemptCount includes the attempt that produced sendErr.
func decideDeliveryOutcome(sendErr error, attemptCount int) deliveryOutcome {
	switch {
	case sendErr == nil:
		return deliveryOutcome{status: DeliverySent}
	case expiredSubscriptionError(sendErr):
		return deliveryOutcome{status: DeliveryFailed, expiredSubscription: true}
	case attemptCount < maxDeliveryAttempts && retryableDeliveryError(sendErr):
		return deliveryOutcome{
			status:     DeliveryPending,
			retryDelay: retryDelay(sendErr, attemptCount),
		}
	default:
		return deliveryOutcome{status: DeliveryFailed}
	}
}

func retryDelay(sendErr error, attemptCount int) time.Duration {
	delay := deliveryBackoff(attemptCount)
	var pushErr *subscriptions.PushServiceError
	if errors.As(sendErr, &pushErr) {
		delay = max(delay, min(pushErr.RetryAfter, maxRetryAfter))
	}
	return delay
}

func deliveryBackoff(attemptCount int) time.Duration {
	attemptCount = max(attemptCount, 1)
	return deliveryRetryDelay * time.Duration(1<<(attemptCount-1))
}

func expiredSubscriptionError(err error) bool {
	var pushErr *subscriptions.PushServiceError
	return errors.As(err, &pushErr) &&
		(pushErr.StatusCode == http.StatusNotFound || pushErr.StatusCode == http.StatusGone)
}

func retryableDeliveryError(err error) bool {
	var pushErr *subscriptions.PushServiceError
	if errors.As(err, &pushErr) {
		return pushErr.StatusCode == http.StatusRequestTimeout ||
			pushErr.StatusCode == http.StatusTooManyRequests ||
			(pushErr.StatusCode >= 500 && pushErr.StatusCode < 600)
	}
	var networkErr net.Error
	return errors.As(err, &networkErr) || errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
}

func (service *DeliveryService) notify(ctx context.Context, delivery Delivery) error {
	notification := delivery.Job.Schedule.Notification
	return service.sender.SendNotification(
		ctx,
		delivery.PushSubscription,
		subscriptions.Notification{
			Title: notification.Title,
			Body:  notification.Body,
			Icon:  notification.Icon,
		},
	)
}
