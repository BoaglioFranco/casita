package scheduling

import "github.com/google/uuid"

type Notification struct {
	ID    uuid.UUID `gorm:"primaryKey;default:uuidv7()"`
	Title string
	Body  string
	Icon  *string
}
