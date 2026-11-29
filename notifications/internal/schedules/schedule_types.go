package schedules

import (
	"time"

	"github.com/google/uuid"
)

type Schedule struct {
	ScheduleID            uuid.UUID `gorm:"primaryKey"`
	ScheduleVersion       int
	Deleted               bool
	StartsAt              time.Time
	RecurrenceRule        *string
	ReminderOffsetMinutes int
	NotificationID        uuid.UUID
}

func (Schedule) TableName() string {
	return "notification_schedules"
}

type Occurrence struct {
	RunsAt          time.Time
	ScheduleID      uuid.UUID
	ScheduleVersion int
	NotificationID  uuid.UUID
}

type JobStatus string

const (
	JobPending   JobStatus = "pending"
	JobExpanded  JobStatus = "expanded"
	JobCancelled JobStatus = "cancelled"
)

type NotificationJob struct {
	ID              uuid.UUID `gorm:"type:uuid;default:uuidv7()"`
	ScheduleID      uuid.UUID
	ScheduleVersion int
	RunsAt          time.Time
	Status          JobStatus `gorm:"default:pending"`
}
