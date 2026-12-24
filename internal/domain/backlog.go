package domain

import "time"

// Backlog contains the number of waiting entries and the origin of the oldest wait.
type Backlog struct {
	Count  int64
	Oldest *time.Time
}
