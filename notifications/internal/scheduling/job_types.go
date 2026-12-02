package scheduling

import (
	"time"

	"github.com/google/uuid"
)

type JobStatus string

const (
	JobPending   JobStatus = "pending"
	JobExpanded  JobStatus = "expanded"
	JobCancelled JobStatus = "cancelled"
)

type Job struct {
	ID              uuid.UUID `gorm:"type:uuid;default:uuidv7()"`
	ScheduleID      uuid.UUID
	ScheduleVersion int
	RunsAt          time.Time
	Status          JobStatus `gorm:"default:pending"`
	Schedule        Schedule  `gorm:"foreignKey:ScheduleID;references:ScheduleID"`
}

func (Job) TableName() string {
	return "notification_jobs"
}
