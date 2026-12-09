package scheduling

import (
	"errors"
	"time"

	"github.com/teambition/rrule-go"
)

// Expand returns pending jobs due in [lowerLimit, upperLimit).
func (schedule Schedule) Expand(lowerLimit time.Time, upperLimit time.Time) ([]Job, error) {
	if upperLimit.Before(lowerLimit) {
		return nil, errors.New("upper limit must not be before lower limit")
	}
	jobs := make([]Job, 0)
	if lowerLimit.Equal(upperLimit) {
		return jobs, nil
	}

	if schedule.RecurrenceRule == nil {
		if isWithinTimeframe(reminderTime(schedule), lowerLimit, upperLimit) {
			job := Job{
				ScheduleID:      schedule.ScheduleID,
				ScheduleVersion: schedule.ScheduleVersion,
				RunsAt:          reminderTime(schedule),
				Status:          JobPending,
			}
			jobs = append(jobs, job)
		}
		return jobs, nil
	}
	rule, err := ParseRecurrenceRule(*schedule.RecurrenceRule, schedule.StartsAt)
	if err != nil {
		return nil, err
	}

	offset := time.Duration(schedule.ReminderOffsetMinutes) * time.Minute
	dates := rule.Between(lowerLimit.Add(offset), upperLimit.Add(offset), true)
	for _, date := range dates {
		notificationTime := date.Add(-offset)
		if isWithinTimeframe(notificationTime, lowerLimit, upperLimit) {
			jobs = append(jobs, Job{
				ScheduleID:      schedule.ScheduleID,
				ScheduleVersion: schedule.ScheduleVersion,
				RunsAt:          notificationTime,
				Status:          JobPending,
			})
		}
	}
	return jobs, nil
}

// ParseRecurrenceRule parses an RRULE whose occurrences start at startsAt.
func ParseRecurrenceRule(recurrenceRule string, startsAt time.Time) (*rrule.RRule, error) {
	options, err := rrule.StrToROption(recurrenceRule)
	if err != nil {
		return nil, err
	}
	options.Dtstart = startsAt.UTC()
	return rrule.NewRRule(*options)
}

func reminderTime(s Schedule) time.Time {
	return s.StartsAt.UTC().Add(-time.Minute * time.Duration(s.ReminderOffsetMinutes))
}

func isWithinTimeframe(date time.Time, lowerLimit time.Time, upperLimit time.Time) bool {
	return !date.Before(lowerLimit) && date.Before(upperLimit)
}
