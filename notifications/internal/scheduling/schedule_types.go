package scheduling

import (
	"time"

	"github.com/BoaglioFranco/casita/notifications/internal/subscriptions"
	"github.com/google/uuid"
)

type ScheduleRecipient struct {
	ScheduleID uuid.UUID `gorm:"primaryKey"`
	UserID     uuid.UUID `gorm:"primaryKey"`

	PushSubscriptions []subscriptions.PushSubscription `gorm:"foreignKey:UserID;references:UserID"`
}

func (ScheduleRecipient) TableName() string {
	return "notification_schedule_recipients"
}

type Schedule struct {
	ScheduleID            uuid.UUID `gorm:"primaryKey"`
	ScheduleVersion       int
	Deleted               bool
	StartsAt              time.Time
	RecurrenceRule        *string
	ReminderOffsetMinutes int
	NotificationID        uuid.UUID
	Notification          Notification
	Recipients            []ScheduleRecipient `gorm:"foreignKey:ScheduleID;references:ScheduleID"`
}

func (Schedule) TableName() string {
	return "notification_schedules"
}
