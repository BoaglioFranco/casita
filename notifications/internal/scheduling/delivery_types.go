package scheduling

import (
	"time"

	"github.com/google/uuid"
)

type DeliveryStatus string

const (
	DeliveryPending    DeliveryStatus = "pending"
	DeliveryProcessing DeliveryStatus = "processing"
	DeliverySent       DeliveryStatus = "sent"
	DeliveryFailed     DeliveryStatus = "failed"
	DeliveryCancelled  DeliveryStatus = "cancelled"
)

type Delivery struct {
	JobID              uuid.UUID      `gorm:"primaryKey"`
	PushSubscriptionID uuid.UUID      `gorm:"primaryKey"`
	Status             DeliveryStatus `gorm:"default:pending"`
	AttemptCount       int
	NextAttemptAt      time.Time `gorm:"default:CURRENT_TIMESTAMP"`
	LastError          *string
	ClaimToken         *uuid.UUID
	ClaimedUntil       *time.Time
}

func (Delivery) TableName() string {
	return "notification_deliveries"
}
