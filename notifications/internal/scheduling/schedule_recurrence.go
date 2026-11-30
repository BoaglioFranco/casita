package scheduling

import (
	"errors"
	"time"

	"github.com/teambition/rrule-go"
)

// Expand returns reminders due in [lowerLimit, upperLimit).
func (schedule Schedule) Expand(lowerLimit time.Time, upperLimit time.Time) ([]Occurrence, error) {
	if upperLimit.Before(lowerLimit) {
		return nil, errors.New("upper limit must not be before lower limit")
	}
	occurrences := make([]Occurrence, 0)
	if lowerLimit.Equal(upperLimit) {
		return occurrences, nil
	}

	if schedule.RecurrenceRule == nil {
		if isWithinTimeframe(reminderTime(schedule), lowerLimit, upperLimit) {
			occ := Occurrence{
				ScheduleID:      schedule.ScheduleID,
				ScheduleVersion: schedule.ScheduleVersion,
				NotificationID:  schedule.NotificationID,
				RunsAt:          reminderTime(schedule),
			}
			occurrences = append(occurrences, occ)
		}
		return occurrences, nil
	}
	options, err := rrule.StrToROption(*schedule.RecurrenceRule)
	if err != nil {
		return nil, err
	}
	options.Dtstart = schedule.StartsAt.UTC()
	rule, err := rrule.NewRRule(*options)
	if err != nil {
		return nil, err
	}

	offset := time.Duration(schedule.ReminderOffsetMinutes) * time.Minute
	dates := rule.Between(lowerLimit.Add(offset), upperLimit.Add(offset), true)
	for _, date := range dates {
		notificationTime := date.Add(-offset)
		if isWithinTimeframe(notificationTime, lowerLimit, upperLimit) {
			occurrences = append(occurrences, Occurrence{
				ScheduleID:      schedule.ScheduleID,
				ScheduleVersion: schedule.ScheduleVersion,
				NotificationID:  schedule.NotificationID,
				RunsAt:          notificationTime,
			})
		}
	}
	return occurrences, nil
}

func reminderTime(s Schedule) time.Time {
	return s.StartsAt.UTC().Add(-time.Minute * time.Duration(s.ReminderOffsetMinutes))
}

func isWithinTimeframe(date time.Time, lowerLimit time.Time, upperLimit time.Time) bool {
	return !date.Before(lowerLimit) && date.Before(upperLimit)
}
