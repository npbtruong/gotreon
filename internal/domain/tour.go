package domain

import "slices"

// Overview tours, one for each area of the site. A tour starts by itself until it is
// finished or skipped once. The guide of a single page is something else: it never
// starts by itself, so nobody has to remember it.
const (
	TourFan    = "fan"
	TourStudio = "studio"
	TourAdmin  = "admin"
	// TourGuest is for visitors without an account, so only their browser remembers it.
	TourGuest = "guest"
)

// AccountTours are the tours an account remembers.
var AccountTours = []string{TourFan, TourStudio, TourAdmin}

// HasSeenTour reports whether the user has finished or skipped a tour.
func (u *User) HasSeenTour(key string) bool { return slices.Contains(u.SeenTours, key) }
