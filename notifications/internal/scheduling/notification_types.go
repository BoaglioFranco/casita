package scheduling

import "github.com/google/uuid"

type Notification struct {
	ID    uuid.UUID
	Title string
	Body  string
	Icon  *string
}
