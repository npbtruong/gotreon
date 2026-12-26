// Package domain holds the entities, enums and pure business rules of Gotreon.
// It must not import any other internal package: every outer layer depends on it,
// never the other way round.
package domain

import (
	"sync/atomic"
	"time"
)

// Model is embedded by every table that has a numeric primary key.
type Model struct {
	ID        int64     `gorm:"primaryKey" json:"id"`
	CreatedAt time.Time `gorm:"index" json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Now is the only clock used by the application. SQLite compares timestamps as
// text, so every stored value has to share the same zone (UTC) and precision.
func Now() time.Time {
	return time.Now().Add(time.Duration(clockShift.Load())).UTC().Truncate(time.Millisecond)
}

var clockShift atomic.Int64

// SetClockShift moves Now away from the system clock. Tests and the demo seeder
// use it to live through months of renewals; a running server never does.
func SetClockShift(d time.Duration) { clockShift.Store(int64(d)) }

// Ptr returns a pointer to v; handy for optional columns.
func Ptr[T any](v T) *T { return &v }

// Page is one page of a paginated listing.
type Page[T any] struct {
	Items   []T   `json:"items"`
	Total   int64 `json:"total"`
	Number  int   `json:"page"`
	PerPage int   `json:"per_page"`
}

func (p Page[T]) Pages() int {
	if p.PerPage <= 0 {
		return 1
	}
	return max(1, int((p.Total+int64(p.PerPage)-1)/int64(p.PerPage)))
}
func (p Page[T]) HasPrev() bool { return p.Number > 1 }
func (p Page[T]) HasNext() bool { return p.Number < p.Pages() }
func (p Page[T]) Prev() int     { return p.Number - 1 }
func (p Page[T]) Next() int     { return p.Number + 1 }
