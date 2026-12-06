package calendar

import "fmt"

const (
	minutesPerHour = 60
	minutesPerDay  = 24 * minutesPerHour
)

func (event *CalendarEvent) ReminderTitle() string {
	return event.Name
}

// ReminderBody is relative ("Starts in 2 hours") because times are stored in
// UTC and the recipient's timezone is unknown.
func (event *CalendarEvent) ReminderBody() string {
	offset := event.NotificationOffsetMinutes
	switch {
	case offset == 0:
		return "Starting now"
	case offset%minutesPerDay == 0:
		return "Starts in " + pluralize(offset/minutesPerDay, "day")
	case offset%minutesPerHour == 0:
		return "Starts in " + pluralize(offset/minutesPerHour, "hour")
	default:
		return "Starts in " + pluralize(offset, "minute")
	}
}

func pluralize(count int, unit string) string {
	if count == 1 {
		return fmt.Sprintf("1 %s", unit)
	}
	return fmt.Sprintf("%d %ss", count, unit)
}
